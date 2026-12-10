package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	amqp "github.com/rabbitmq/amqp091-go"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/testsupport"
)

const (
	redisImage    = "redis:8.8.5-alpine"
	wiremockImage = "wiremock/wiremock:3.13.2"
	startTimeout  = 30 * time.Second
	eventTimeout  = 10 * time.Second
)

type api struct {
	baseURL     string
	databaseURL string
	rabbitmqURL string
	collector   *testsupport.Collector
	stop        func() error
}

type quote struct {
	ID                int64  `json:"id"`
	InsurancePolicyID *int64 `json:"insurance_policy_id"`
	ProductID         string `json:"product_id"`
}

func startRedis(t *testing.T) string {
	t.Helper()
	ctx := context.Background()
	container, err := testcontainers.Run(ctx, redisImage,
		testcontainers.WithExposedPorts("6379/tcp"),
		testcontainers.WithWaitStrategy(wait.ForListeningPort("6379/tcp")),
	)
	testcontainers.CleanupContainer(t, container)
	if err != nil {
		t.Fatalf("start redis: %v", err)
	}
	addr, err := container.PortEndpoint(ctx, "6379/tcp", "")
	if err != nil {
		t.Fatalf("redis address: %v", err)
	}
	return addr
}

func startCatalog(t *testing.T) string {
	t.Helper()
	ctx := context.Background()
	mocks := testsupport.ProjectPath(t, "mocks", "catalog")
	container, err := testcontainers.Run(ctx, wiremockImage,
		testcontainers.WithExposedPorts("8080/tcp"),
		testcontainers.WithFiles(
			testcontainers.ContainerFile{HostFilePath: mocks + "/mappings", ContainerFilePath: "/home/wiremock/mappings", FileMode: 0o755},
			testcontainers.ContainerFile{HostFilePath: mocks + "/__files", ContainerFilePath: "/home/wiremock/__files", FileMode: 0o755},
		),
		testcontainers.WithWaitStrategy(wait.ForHTTP("/__admin/health").WithPort("8080/tcp")),
	)
	testcontainers.CleanupContainer(t, container)
	if err != nil {
		t.Fatalf("start catalog: %v", err)
	}
	url, err := container.PortEndpoint(ctx, "8080/tcp", "http")
	if err != nil {
		t.Fatalf("catalog url: %v", err)
	}
	return url
}

func freePort(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("find a free port: %v", err)
	}
	defer listener.Close()
	return strconv.Itoa(listener.Addr().(*net.TCPAddr).Port)
}

func startAPI(t *testing.T) api {
	t.Helper()
	testsupport.SkipWithoutDocker(t)
	broker := testsupport.StartRabbitMQ(t)
	rabbitmqURL, err := broker.AmqpURL(context.Background())
	if err != nil {
		t.Fatalf("amqp url: %v", err)
	}
	port := freePort(t)
	t.Setenv("PORT", port)
	t.Setenv("API_DOCS_DIR", testsupport.ProjectPath(t, "api"))
	t.Setenv("CATALOG_URL", startCatalog(t))
	t.Setenv("REDIS_ADDR", startRedis(t))
	databaseURL := testsupport.StartPostgres(t)
	t.Setenv("DATABASE_URL", databaseURL)
	t.Setenv("RABBITMQ_URL", rabbitmqURL)
	t.Setenv("OUTBOX_POLL_INTERVAL", "100ms")
	collector := testsupport.StartCollector(t)
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", collector.URL)
	t.Setenv("OTEL_BSP_SCHEDULE_DELAY", "100")

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	var runErr error
	go func() {
		defer close(done)
		runErr = run(ctx, slog.New(slog.NewJSONHandler(t.Output(), nil)))
	}()
	started := api{
		baseURL:     "http://127.0.0.1:" + port,
		databaseURL: databaseURL,
		rabbitmqURL: rabbitmqURL,
		collector:   collector,
		stop: sync.OnceValue(func() error {
			cancel()
			<-done
			return runErr
		}),
	}
	t.Cleanup(func() {
		if err := started.stop(); err != nil {
			t.Errorf("api stopped with error: %v", err)
		}
	})

	deadline := time.After(startTimeout)
	for !started.ready() {
		select {
		case <-done:
			t.Fatalf("api stopped before answering /ready: %v", runErr)
		case <-deadline:
			t.Fatalf("api not ready within %s", startTimeout)
		case <-time.After(50 * time.Millisecond):
		}
	}
	return started
}

func (a api) ready() bool {
	response, err := http.Get(a.baseURL + "/ready")
	if err != nil {
		return false
	}
	defer response.Body.Close()
	return response.StatusCode == http.StatusOK
}

func (a api) healthy() bool {
	response, err := http.Get(a.baseURL + "/health")
	if err != nil {
		return false
	}
	defer response.Body.Close()
	return response.StatusCode == http.StatusOK
}

func (a api) scrape(t *testing.T) string {
	t.Helper()
	response, err := http.Get(a.baseURL + "/metrics")
	if err != nil {
		t.Fatalf("get /metrics: %v", err)
	}
	defer response.Body.Close()
	return string(read(t, response, http.StatusOK))
}

func (a api) consuming(t *testing.T) bool {
	t.Helper()
	queue, err := a.channel(t).QueueDeclarePassive("insurance-policy-created", true, false, false, false, nil)
	return err == nil && queue.Consumers > 0
}

func (a api) channel(t *testing.T) *amqp.Channel {
	t.Helper()
	conn, err := amqp.Dial(a.rabbitmqURL)
	if err != nil {
		t.Fatalf("dial rabbitmq: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	channel, err := conn.Channel()
	if err != nil {
		t.Fatalf("open channel: %v", err)
	}
	return channel
}

func (a api) createQuote(t *testing.T) quote {
	t.Helper()
	request, err := os.Open(filepath.Join("testdata", "quote_request.json"))
	if err != nil {
		t.Fatalf("read quote request: %v", err)
	}
	defer request.Close()

	response, err := http.Post(a.baseURL+"/quotes", "application/json", request)
	if err != nil {
		t.Fatalf("create quote: %v", err)
	}
	defer response.Body.Close()
	created := decode[quote](t, read(t, response, http.StatusCreated))
	if location := response.Header.Get("Location"); location != "/quotes/"+strconv.FormatInt(created.ID, 10) {
		t.Fatalf("expected the location of quote %d, got %q", created.ID, location)
	}
	return created
}

func (a api) getQuote(t *testing.T, id int64) quote {
	t.Helper()
	response, err := http.Get(a.baseURL + "/quotes/" + strconv.FormatInt(id, 10))
	if err != nil {
		t.Fatalf("get quote %d: %v", id, err)
	}
	defer response.Body.Close()
	return decode[quote](t, read(t, response, http.StatusOK))
}

func read(t *testing.T, response *http.Response, status int) []byte {
	t.Helper()
	body, _ := io.ReadAll(response.Body)
	if response.StatusCode != status {
		t.Fatalf("expected status %d, got %d: %s", status, response.StatusCode, body)
	}
	return body
}

func decode[T any](t *testing.T, body []byte) T {
	t.Helper()
	var value T
	if err := json.Unmarshal(body, &value); err != nil {
		t.Fatalf("decode %s: %v", body, err)
	}
	return value
}

func receive(t *testing.T, channel *amqp.Channel, queue string) amqp.Delivery {
	t.Helper()
	var message amqp.Delivery
	eventually(t, "a message in "+queue, func() bool {
		var ok bool
		message, ok, _ = channel.Get(queue, true)
		return ok
	})
	return message
}

func eventually(t *testing.T, what string, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(eventTimeout)
	for !condition() {
		if time.Now().After(deadline) {
			t.Fatalf("expected %s within %s", what, eventTimeout)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func issuePolicy(t *testing.T, channel *amqp.Channel, quoteID, policyID int64, headers amqp.Table) {
	t.Helper()
	err := channel.PublishWithContext(context.Background(), "insurance.events", "insurance-policy-created", false, false, amqp.Publishing{
		ContentType: "application/json",
		MessageId:   fmt.Sprintf("policy-%d", policyID),
		Headers:     headers,
		Body:        fmt.Appendf(nil, `{"policy_id":%d,"quote_id":%d,"issued_at":"2026-12-08T10:00:00Z"}`, policyID, quoteID),
	})
	if err != nil {
		t.Fatalf("publish insurance-policy-created: %v", err)
	}
}

func pending(t *testing.T, channel *amqp.Channel, queue string) int {
	t.Helper()
	declared, err := channel.QueueDeclarePassive(queue, true, false, false, false, nil)
	if err != nil {
		t.Fatalf("inspect %s: %v", queue, err)
	}
	return declared.Messages
}

func lockQuote(t *testing.T, databaseURL string, id int64) (pgx.Tx, func() int) {
	t.Helper()
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, databaseURL)
	if err != nil {
		t.Fatalf("connect to the database: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close(ctx) })
	tx, err := conn.Begin(ctx)
	if err == nil {
		_, err = tx.Exec(ctx, "SELECT 1 FROM quotes WHERE id = $1 FOR UPDATE", id)
	}
	if err != nil {
		t.Fatalf("lock quote %d: %v", id, err)
	}
	waiting := func() int {
		var count int
		_ = tx.QueryRow(ctx, "SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock'").Scan(&count)
		return count
	}
	return tx, waiting
}

func TestEndToEnd(t *testing.T) {
	app := startAPI(t)

	t.Run("is ready once the database answers and the consumer subscribed", func(t *testing.T) {
		response, err := http.Get(app.baseURL + "/ready")
		if err != nil {
			t.Fatalf("get /ready: %v", err)
		}
		defer response.Body.Close()
		body := read(t, response, http.StatusOK)

		if want := `{"status":"ready","checks":{"consumer":"up","database":"up"}}`; strings.TrimSpace(string(body)) != want {
			t.Fatalf("expected %s, got %s", want, body)
		}
		if !app.consuming(t) {
			t.Fatal("expected a consumer on insurance-policy-created once ready")
		}
	})

	t.Run("traces a quote through the catalog, the cache and the broker", func(t *testing.T) {
		channel := app.channel(t)
		created := app.createQuote(t)
		message := receive(t, channel, "insurance-quote-received")
		issuePolicy(t, channel, created.ID, 756968, amqp.Table{"traceparent": message.Headers["traceparent"]})

		var server testsupport.Span
		eventually(t, "the POST /quotes span", func() bool {
			for _, span := range app.collector.Spans() {
				if span.Name == "POST /quotes" {
					server = span
					return true
				}
			}
			return false
		})
		eventually(t, "the insurance-policy-created span", func() bool {
			return slices.ContainsFunc(app.collector.Spans(), func(span testsupport.Span) bool { return span.Name == "process insurance-policy-created" })
		})
		var catalog, cache, published, processed int
		for _, span := range app.collector.Spans() {
			if span.TraceID != server.TraceID {
				continue
			}
			if span.Name == "publish insurance.events" && span.Kind == "SPAN_KIND_PRODUCER" && span.Attributes["messaging.message.id"] == message.MessageId {
				published++
			}
			if span.Name == "process insurance-policy-created" && span.Kind == "SPAN_KIND_CONSUMER" {
				processed++
			}
			if span.Kind == "SPAN_KIND_CLIENT" && strings.HasPrefix(span.Attributes["url.full"], os.Getenv("CATALOG_URL")) {
				catalog++
			}
			if span.Attributes["db.system.name"] == "redis" || span.Attributes["db.system"] == "redis" {
				cache++
			}
		}
		if server.Service != "insurance-quote-api" || server.Kind != "SPAN_KIND_SERVER" || catalog != 2 || cache == 0 || published != 1 || processed != 1 {
			t.Fatalf("expected one trace from the request to the policy, got %+v with %d catalog, %d cache, %d publish and %d process spans", server, catalog, cache, published, processed)
		}
	})

	t.Run("attaches the issued policy to the quote it created", func(t *testing.T) {
		channel := app.channel(t)
		created := app.createQuote(t)
		if created.InsurancePolicyID != nil {
			t.Fatalf("expected a new quote without policy, got %d", *created.InsurancePolicyID)
		}

		message := receive(t, channel, "insurance-quote-received")
		published := decode[quote](t, message.Body)
		if published.ID != created.ID || published.ProductID != created.ProductID || message.Type != "insurance-quote-received" || message.MessageId == "" {
			t.Fatalf("expected insurance-quote-received for quote %d with a message id, got %s (type %q, id %q)", created.ID, message.Body, message.Type, message.MessageId)
		}

		policyID := int64(756969)
		issuePolicy(t, channel, created.ID, policyID, nil)

		var attached quote
		eventually(t, "the policy on the quote", func() bool {
			attached = app.getQuote(t, created.ID)
			return attached.InsurancePolicyID != nil
		})
		if *attached.InsurancePolicyID != policyID {
			t.Fatalf("expected policy %d on quote %d, got %d", policyID, created.ID, *attached.InsurancePolicyID)
		}
		if dead := pending(t, channel, "insurance-policy-created.dlq"); dead != 0 {
			t.Fatalf("expected nothing dead lettered, got %d", dead)
		}
		exposition := app.scrape(t)
		for _, want := range []string{
			`policy_issued_messages_total{outcome="attached"} 2`,
			`http_server_request_duration_seconds_count{code="201",method="POST",route="/quotes"} 2`,
		} {
			if !strings.Contains(exposition, want+"\n") {
				t.Errorf("expected %q in /metrics", want)
			}
		}
	})

	t.Run("fails to start when the broker is unreachable", func(t *testing.T) {
		t.Setenv("RABBITMQ_URL", unreachableBroker)

		if err := runBriefly(t); err == nil || !strings.Contains(err.Error(), "rabbitmq: dial") {
			t.Fatalf("expected a rabbitmq dial error, got %v", err)
		}
	})

	t.Run("fails to start when the port is taken", func(t *testing.T) {
		listener, err := net.Listen("tcp", ":0")
		if err != nil {
			t.Fatalf("take a port: %v", err)
		}
		defer listener.Close()
		t.Setenv("PORT", strconv.Itoa(listener.Addr().(*net.TCPAddr).Port))

		started := time.Now()
		err = runBriefly(t)

		var listenErr *net.OpError
		if !errors.As(err, &listenErr) || listenErr.Op != "listen" {
			t.Fatalf("expected a listen error, got %v", err)
		}
		if elapsed := time.Since(started); elapsed > eventTimeout {
			t.Fatalf("expected the relay and the consumer stopped right away, took %s", elapsed)
		}
	})

	t.Run("finishes the policy in flight before stopping", func(t *testing.T) {
		ctx := context.Background()
		channel := app.channel(t)
		created := app.createQuote(t)
		lock, waiting := lockQuote(t, app.databaseURL, created.ID)
		policyID := int64(756970)
		issuePolicy(t, channel, created.ID, policyID, nil)
		eventually(t, "the consumer waiting on the locked quote", func() bool { return waiting() == 1 })

		stopped := make(chan error, 1)
		go func() { stopped <- app.stop() }()
		select {
		case err := <-stopped:
			t.Fatalf("expected stop to wait for the policy in flight, it returned %v", err)
		case <-time.After(300 * time.Millisecond):
		}
		if err := lock.Commit(ctx); err != nil {
			t.Fatalf("release quote %d: %v", created.ID, err)
		}
		select {
		case err := <-stopped:
			if err != nil {
				t.Fatalf("expected a clean stop, got %v", err)
			}
		case <-time.After(eventTimeout):
			t.Fatalf("expected the api stopped within %s", eventTimeout)
		}

		var attached int64
		if err := lock.Conn().QueryRow(ctx, "SELECT insurance_policy_id FROM quotes WHERE id = $1", created.ID).Scan(&attached); err != nil || attached != policyID {
			t.Fatalf("expected policy %d on quote %d, got %d (%v)", policyID, created.ID, attached, err)
		}
		if queued, dead := pending(t, channel, "insurance-policy-created"), pending(t, channel, "insurance-policy-created.dlq"); queued != 0 || dead != 0 {
			t.Fatalf("expected the policy acked, got %d queued and %d dead lettered", queued, dead)
		}
		if app.healthy() || app.consuming(t) {
			t.Fatal("expected the server and the consumer gone after stopping")
		}
	})
}

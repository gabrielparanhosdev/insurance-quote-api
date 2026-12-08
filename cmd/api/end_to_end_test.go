package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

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
	rabbitmqURL string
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
	t.Setenv("DATABASE_URL", testsupport.StartPostgres(t))
	t.Setenv("RABBITMQ_URL", rabbitmqURL)
	t.Setenv("OUTBOX_POLL_INTERVAL", "100ms")

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	var runErr error
	go func() {
		defer close(done)
		runErr = run(ctx, slog.New(slog.NewJSONHandler(t.Output(), nil)))
	}()
	started := api{
		baseURL:     "http://127.0.0.1:" + port,
		rabbitmqURL: rabbitmqURL,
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
	for !started.healthy() {
		select {
		case <-done:
			t.Fatalf("api stopped before answering /health: %v", runErr)
		case <-deadline:
			t.Fatalf("api not healthy within %s", startTimeout)
		case <-time.After(50 * time.Millisecond):
		}
	}
	eventually(t, "a consumer on policy.issued", func() bool { return started.consuming(t) })
	return started
}

func (a api) healthy() bool {
	response, err := http.Get(a.baseURL + "/health")
	if err != nil {
		return false
	}
	defer response.Body.Close()
	return response.StatusCode == http.StatusOK
}

func (a api) consuming(t *testing.T) bool {
	t.Helper()
	queue, err := a.channel(t).QueueDeclarePassive("policy.issued", true, false, false, false, nil)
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

func TestEndToEnd(t *testing.T) {
	app := startAPI(t)

	t.Run("attaches the issued policy to the quote it created", func(t *testing.T) {
		channel := app.channel(t)
		created := app.createQuote(t)
		if created.InsurancePolicyID != nil {
			t.Fatalf("expected a new quote without policy, got %d", *created.InsurancePolicyID)
		}

		message := receive(t, channel, "quote.received")
		published := decode[quote](t, message.Body)
		if published.ID != created.ID || published.ProductID != created.ProductID || message.Type != "quote.received" || message.MessageId == "" {
			t.Fatalf("expected quote.received for quote %d with a message id, got %s (type %q, id %q)", created.ID, message.Body, message.Type, message.MessageId)
		}

		policyID := int64(756969)
		err := channel.PublishWithContext(context.Background(), "insurance.events", "policy.issued", false, false, amqp.Publishing{
			ContentType: "application/json",
			MessageId:   "019b0f6e-5c00-7000-8000-000000000003",
			Body:        fmt.Appendf(nil, `{"policy_id":%d,"quote_id":%d,"issued_at":"2026-12-08T10:00:00Z"}`, policyID, created.ID),
		})
		if err != nil {
			t.Fatalf("publish policy.issued: %v", err)
		}

		var attached quote
		eventually(t, "the policy on the quote", func() bool {
			attached = app.getQuote(t, created.ID)
			return attached.InsurancePolicyID != nil
		})
		if *attached.InsurancePolicyID != policyID {
			t.Fatalf("expected policy %d on quote %d, got %d", policyID, created.ID, *attached.InsurancePolicyID)
		}
		if dead, err := channel.QueueDeclarePassive("policy.issued.dlq", true, false, false, false, nil); err != nil || dead.Messages != 0 {
			t.Fatalf("expected nothing dead lettered, got %d (%v)", dead.Messages, err)
		}
	})

	t.Run("stops cleanly when the context is canceled", func(t *testing.T) {
		if err := app.stop(); err != nil {
			t.Fatalf("expected a clean stop, got %v", err)
		}
		if app.healthy() {
			t.Fatal("expected the server to be closed after stopping")
		}
		if app.consuming(t) {
			t.Fatal("expected the consumer gone after stopping")
		}
	})
}

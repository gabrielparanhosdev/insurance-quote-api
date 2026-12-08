package rabbitmq_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
	"github.com/testcontainers/testcontainers-go"
	tcrabbitmq "github.com/testcontainers/testcontainers-go/modules/rabbitmq"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/adapter/rabbitmq"
	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain"
	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain/domaintest"
)

const (
	rabbitmqImage = "rabbitmq:4.4.1-management-alpine"
	exchange      = "insurance.events"
	queue         = "quote.received"
	eventID       = "019b0f6e-5c00-7000-8000-000000000001"
	timeout       = 5 * time.Second
)

type broker struct {
	container *tcrabbitmq.RabbitMQContainer
	url       string
	adminURL  string
}

func startBroker(t *testing.T) broker {
	t.Helper()
	if testing.Short() {
		t.Skip("integration test needs Docker; skipped with -short")
	}
	ctx := context.Background()

	container, err := tcrabbitmq.Run(ctx, rabbitmqImage,
		tcrabbitmq.WithAdminUsername("quotes"),
		tcrabbitmq.WithAdminPassword("quotes"),
	)
	testcontainers.CleanupContainer(t, container)
	if err != nil {
		t.Fatalf("start rabbitmq: %v", err)
	}
	url, err := container.AmqpURL(ctx)
	if err != nil {
		t.Fatalf("amqp url: %v", err)
	}
	adminURL, err := container.HttpURL(ctx)
	if err != nil {
		t.Fatalf("management url: %v", err)
	}
	return broker{container: container, url: url, adminURL: adminURL}
}

func (b broker) admin(t *testing.T, method, path, body string) []byte {
	t.Helper()
	request, err := http.NewRequest(method, b.adminURL+"/api/"+path, strings.NewReader(body))
	if err != nil {
		t.Fatalf("management request: %v", err)
	}
	request.SetBasicAuth("quotes", "quotes")
	request.Header.Set("Content-Type", "application/json")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer response.Body.Close()
	payload, _ := io.ReadAll(response.Body)
	if response.StatusCode >= 300 {
		t.Fatalf("%s %s = %d: %s", method, path, response.StatusCode, payload)
	}
	return payload
}

func (b broker) describe(t *testing.T, kind, vhost, name string) map[string]any {
	t.Helper()
	var resource map[string]any
	if err := json.Unmarshal(b.admin(t, http.MethodGet, kind+"/"+url.PathEscape(vhost)+"/"+url.PathEscape(name), ""), &resource); err != nil {
		t.Fatalf("decode %s %s: %v", kind, name, err)
	}
	return resource
}

func (b broker) run(t *testing.T, cmd ...string) string {
	t.Helper()
	code, reader, err := b.container.Exec(context.Background(), cmd)
	if err != nil {
		t.Fatalf("%v: %v", cmd, err)
	}
	output, _ := io.ReadAll(reader)
	if code != 0 {
		t.Fatalf("%v exited with %d: %s", cmd, code, output)
	}
	return string(output)
}

func vhostName(t *testing.T) string {
	return strings.NewReplacer("/", "-", " ", "-").Replace(t.Name())
}

func (b broker) vhost(t *testing.T) string {
	t.Helper()
	name := vhostName(t)
	b.admin(t, http.MethodPut, "vhosts/"+url.PathEscape(name), "")
	b.admin(t, http.MethodPut, "permissions/"+url.PathEscape(name)+"/quotes", `{"configure":".*","write":".*","read":".*"}`)
	return name
}

func (b broker) channel(t *testing.T, vhost string) *amqp.Channel {
	t.Helper()
	conn, err := amqp.Dial(b.url + "/" + vhost)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	channel, err := conn.Channel()
	if err != nil {
		t.Fatalf("channel: %v", err)
	}
	return channel
}

func (b broker) publisher(t *testing.T, vhost string) *rabbitmq.Publisher {
	t.Helper()
	return b.publisherWithTimeout(t, vhost, timeout)
}

func (b broker) publisherWithTimeout(t *testing.T, vhost string, timeout time.Duration) *rabbitmq.Publisher {
	t.Helper()
	publisher, err := rabbitmq.NewPublisher(b.url+"/"+vhost, timeout)
	if err != nil {
		t.Fatalf("new publisher: %v", err)
	}
	t.Cleanup(func() { _ = publisher.Close() })
	return publisher
}

func storedQuote() domain.Quote {
	quote, _, _ := domaintest.ValidScenario()
	quote.ID = 22345
	quote.CreatedAt = time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	quote.UpdatedAt = quote.CreatedAt
	return quote
}

func received(quote domain.Quote) domain.QuoteReceived {
	return domain.QuoteReceived{ID: eventID, OccurredAt: quote.CreatedAt, Quote: quote}
}

func waitUntil(t *testing.T, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !condition() {
		if time.Now().After(deadline) {
			t.Fatal("condition not met within 10s")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func assertSameJSON(t *testing.T, want, got []byte) {
	t.Helper()
	var wantValue, gotValue any
	if err := json.Unmarshal(want, &wantValue); err != nil {
		t.Fatalf("decode expected json: %v", err)
	}
	if err := json.Unmarshal(got, &gotValue); err != nil {
		t.Fatalf("decode message body: %v", err)
	}
	if !reflect.DeepEqual(wantValue, gotValue) {
		t.Fatalf("expected %s, got %s", want, got)
	}
}

func TestPublisher(t *testing.T) {
	b := startBroker(t)
	ctx := context.Background()

	t.Run("declares a durable topic exchange and a quorum queue", func(t *testing.T) {
		vhost := b.vhost(t)

		b.publisher(t, vhost)

		declared := b.describe(t, "exchanges", vhost, exchange)
		if declared["type"] != "topic" || declared["durable"] != true {
			t.Fatalf("expected durable topic exchange %s, got %v", exchange, declared)
		}
		declared = b.describe(t, "queues", vhost, queue)
		if declared["type"] != "quorum" || declared["durable"] != true {
			t.Fatalf("expected durable quorum queue %s, got %v", queue, declared)
		}
		bindings := b.admin(t, http.MethodGet, "bindings/"+url.PathEscape(vhost)+"/e/"+exchange+"/q/"+queue, "")
		if !strings.Contains(string(bindings), `"routing_key":"quote.received"`) {
			t.Fatalf("expected %s bound to %s with key quote.received, got %s", queue, exchange, bindings)
		}
	})

	t.Run("identifies its connection to the broker", func(t *testing.T) {
		vhost := b.vhost(t)

		b.publisher(t, vhost)

		waitUntil(t, func() bool {
			connections := b.admin(t, http.MethodGet, "vhosts/"+url.PathEscape(vhost)+"/connections", "")
			return strings.Contains(string(connections), `"connection_name":"insurance-quote-api"`)
		})
	})

	t.Run("starting again keeps the topology", func(t *testing.T) {
		vhost := b.vhost(t)
		b.publisher(t, vhost)

		again, err := rabbitmq.NewPublisher(b.url+"/"+vhost, timeout)
		if err != nil {
			t.Fatalf("expected idempotent topology, got %v", err)
		}
		_ = again.Close()
	})

	t.Run("publishes quote.received as a persistent json message", func(t *testing.T) {
		vhost := b.vhost(t)
		publisher := b.publisher(t, vhost)

		if err := publisher.PublishQuoteReceived(ctx, received(storedQuote())); err != nil {
			t.Fatalf("publish: %v", err)
		}

		message, ok, err := b.channel(t, vhost).Get(queue, true)
		if err != nil || !ok {
			t.Fatalf("expected a message in %s, got ok=%v (%v)", queue, ok, err)
		}
		want, err := os.ReadFile(filepath.Join("testdata", "quote_received.json"))
		if err != nil {
			t.Fatalf("read golden message: %v", err)
		}
		assertSameJSON(t, want, message.Body)
		if message.Exchange != exchange || message.RoutingKey != "quote.received" {
			t.Fatalf("expected %s with key quote.received, got %s with key %s", exchange, message.Exchange, message.RoutingKey)
		}
		if message.ContentType != "application/json" || message.DeliveryMode != amqp.Persistent || message.Type != "quote.received" {
			t.Fatalf("unexpected properties: content type %q, delivery mode %d, type %q", message.ContentType, message.DeliveryMode, message.Type)
		}
		if message.MessageId != eventID || !message.Timestamp.Equal(storedQuote().CreatedAt) {
			t.Fatalf("expected message %s at %v, got %s at %v", eventID, storedQuote().CreatedAt, message.MessageId, message.Timestamp)
		}
	})

	t.Run("carries the insurance policy id when there is one", func(t *testing.T) {
		vhost := b.vhost(t)
		publisher := b.publisher(t, vhost)
		quote := storedQuote()
		policy := int64(756969)
		quote.InsurancePolicyID = &policy

		if err := publisher.PublishQuoteReceived(ctx, received(quote)); err != nil {
			t.Fatalf("publish: %v", err)
		}

		message, ok, err := b.channel(t, vhost).Get(queue, true)
		if err != nil || !ok {
			t.Fatalf("expected a message in %s, got ok=%v (%v)", queue, ok, err)
		}
		var body struct {
			InsurancePolicyID *int64 `json:"insurance_policy_id"`
		}
		if err := json.Unmarshal(message.Body, &body); err != nil || body.InsurancePolicyID == nil || *body.InsurancePolicyID != policy {
			t.Fatalf("expected insurance_policy_id %d, got %s (%v)", policy, message.Body, err)
		}
	})

	t.Run("reconnects after the broker drops the connection", func(t *testing.T) {
		vhost := b.vhost(t)
		publisher := b.publisher(t, vhost)
		b.run(t, "rabbitmqctl", "close_all_connections", "--vhost", vhost, "test")
		waitUntil(t, publisher.Disconnected)

		err := publisher.PublishQuoteReceived(ctx, received(storedQuote()))

		if err != nil {
			t.Fatalf("expected publish after reconnect, got %v", err)
		}
		if _, ok, _ := b.channel(t, vhost).Get(queue, true); !ok {
			t.Fatal("expected the message published after reconnect")
		}
	})

	t.Run("reports a failed reconnect", func(t *testing.T) {
		vhost := b.vhost(t)
		publisher := b.publisher(t, vhost)
		b.admin(t, http.MethodDelete, "vhosts/"+url.PathEscape(vhost), "")
		waitUntil(t, publisher.Disconnected)

		err := publisher.PublishQuoteReceived(ctx, received(storedQuote()))

		if err == nil || !strings.Contains(err.Error(), "reconnect") {
			t.Fatalf("expected reconnect error, got %v", err)
		}
	})

	t.Run("a message the broker rejects is an error", func(t *testing.T) {
		vhost := b.vhost(t)
		publisher := b.publisher(t, vhost)
		channel := b.channel(t, vhost)
		if _, err := channel.QueueDeclare("full", true, false, false, false, amqp.Table{"x-max-length": 0, "x-overflow": "reject-publish"}); err != nil {
			t.Fatalf("declare full queue: %v", err)
		}
		if err := channel.QueueBind("full", "quote.received", exchange, false, nil); err != nil {
			t.Fatalf("bind full queue: %v", err)
		}

		err := publisher.PublishQuoteReceived(ctx, received(storedQuote()))

		if err == nil || !strings.Contains(err.Error(), "not confirmed") {
			t.Fatalf("expected not confirmed error, got %v", err)
		}
	})

	t.Run("a confirm that does not arrive in time is an error", func(t *testing.T) {
		vhost := b.vhost(t)
		publisher := b.publisherWithTimeout(t, vhost, 500*time.Millisecond)
		b.run(t, "rabbitmqctl", "set_vm_memory_high_watermark", "0")
		t.Cleanup(func() { b.run(t, "rabbitmqctl", "set_vm_memory_high_watermark", "0.6") })

		err := publisher.PublishQuoteReceived(ctx, received(storedQuote()))

		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("expected deadline exceeded, got %v", err)
		}
	})

	t.Run("canceled context is not published", func(t *testing.T) {
		vhost := b.vhost(t)
		publisher := b.publisher(t, vhost)
		canceled, cancel := context.WithCancel(ctx)
		cancel()

		err := publisher.PublishQuoteReceived(canceled, received(storedQuote()))

		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
		if _, ok, _ := b.channel(t, vhost).Get(queue, true); ok {
			t.Fatal("expected no message for a canceled publish")
		}
	})

	t.Run("payload that cannot be encoded is not published", func(t *testing.T) {
		vhost := b.vhost(t)
		publisher := b.publisher(t, vhost)

		err := publisher.Publish(ctx, "quote.received", make(chan int))

		if err == nil {
			t.Fatal("expected encode error, got nil")
		}
		if _, ok, _ := b.channel(t, vhost).Get(queue, true); ok {
			t.Fatal("expected no message for a payload that cannot be encoded")
		}
	})

	t.Run("conflicting topology fails to start", func(t *testing.T) {
		vhost := b.vhost(t)
		if err := b.channel(t, vhost).ExchangeDeclare(exchange, amqp.ExchangeFanout, true, false, false, false, nil); err != nil {
			t.Fatalf("declare conflicting exchange: %v", err)
		}

		_, err := rabbitmq.NewPublisher(b.url+"/"+vhost, timeout)

		if err == nil || !strings.Contains(err.Error(), "declare topology") {
			t.Fatalf("expected topology error, got %v", err)
		}
	})

	t.Run("unreachable broker fails to start", func(t *testing.T) {
		_, err := rabbitmq.NewPublisher("amqp://quotes:quotes@127.0.0.1:1/", timeout)

		if err == nil || !strings.Contains(err.Error(), "dial") {
			t.Fatalf("expected dial error, got %v", err)
		}
	})

	t.Run("a broker that never answers fails within the timeout", func(t *testing.T) {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatalf("listen: %v", err)
		}
		t.Cleanup(func() { _ = listener.Close() })
		go func() {
			for {
				conn, err := listener.Accept()
				if err != nil {
					return
				}
				t.Cleanup(func() { _ = conn.Close() })
			}
		}()
		started := time.Now()

		_, err = rabbitmq.NewPublisher("amqp://quotes:quotes@"+listener.Addr().String()+"/", 200*time.Millisecond)

		if err == nil || time.Since(started) > 2*time.Second {
			t.Fatalf("expected a dial error within the timeout, got %v after %v", err, time.Since(started))
		}
	})

	t.Run("close disconnects", func(t *testing.T) {
		publisher, err := rabbitmq.NewPublisher(b.url+"/"+b.vhost(t), timeout)
		if err != nil {
			t.Fatalf("new publisher: %v", err)
		}

		if err := publisher.Close(); err != nil || !publisher.Disconnected() {
			t.Fatalf("expected closed connection, got disconnected=%v (%v)", publisher.Disconnected(), err)
		}
	})
}

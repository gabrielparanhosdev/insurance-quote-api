package rabbitmq_test

import (
	"context"
	"encoding/json"
	"errors"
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
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/adapter/rabbitmq"
	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain"
	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain/domaintest"
	"github.com/gabrielparanhosdev/insurance-quote-api/internal/testsupport"
)

const (
	queue   = "insurance-quote-received"
	eventID = "019b0f6e-5c00-7000-8000-000000000001"
)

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
		if !strings.Contains(string(bindings), `"routing_key":"insurance-quote-received"`) {
			t.Fatalf("expected %s bound to %s with key insurance-quote-received, got %s", queue, exchange, bindings)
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

	t.Run("publishes insurance-quote-received as a persistent json message", func(t *testing.T) {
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
		if message.Exchange != exchange || message.RoutingKey != "insurance-quote-received" {
			t.Fatalf("expected %s with key insurance-quote-received, got %s with key %s", exchange, message.Exchange, message.RoutingKey)
		}
		if message.ContentType != "application/json" || message.DeliveryMode != amqp.Persistent || message.Type != "insurance-quote-received" {
			t.Fatalf("unexpected properties: content type %q, delivery mode %d, type %q", message.ContentType, message.DeliveryMode, message.Type)
		}
		if message.MessageId != eventID || !message.Timestamp.Equal(storedQuote().CreatedAt) {
			t.Fatalf("expected message %s at %v, got %s at %v", eventID, storedQuote().CreatedAt, message.MessageId, message.Timestamp)
		}
	})

	t.Run("traces the publish and passes the trace on in the headers", func(t *testing.T) {
		recorder := testsupport.RecordSpans(t)
		vhost := b.vhost(t)
		publisher := b.publisher(t, vhost)
		traced, parent := otel.Tracer("test").Start(ctx, "POST /quotes")

		if err := publisher.PublishQuoteReceived(traced, received(storedQuote())); err != nil {
			t.Fatalf("publish: %v", err)
		}
		parent.End()

		spans := recorder.Ended()
		if len(spans) != 2 {
			t.Fatalf("expected the publish span and its parent, got %d spans", len(spans))
		}
		span := spans[0]
		if span.Name() != "publish insurance.events" || span.SpanKind() != trace.SpanKindProducer || span.Parent().SpanID() != parent.SpanContext().SpanID() || span.Status().Code != codes.Unset {
			t.Fatalf("expected a publish insurance.events producer span under the request, got %q kind %v parent %s status %v", span.Name(), span.SpanKind(), span.Parent().SpanID(), span.Status())
		}
		for key, want := range map[attribute.Key]string{
			"messaging.system.name":            "rabbitmq",
			"messaging.operation.type":         "send",
			"messaging.operation.name":         "publish",
			"messaging.destination.name":       exchange,
			"rabbitmq.destination.routing_key": "insurance-quote-received",
			"messaging.message.id":             eventID,
		} {
			if got, _ := testsupport.SpanAttribute(span, key); got.AsString() != want {
				t.Errorf("expected %s = %q, got %q", key, want, got.AsString())
			}
		}
		message, ok, err := b.channel(t, vhost).Get(queue, true)
		if err != nil || !ok {
			t.Fatalf("expected a message in %s, got ok=%v (%v)", queue, ok, err)
		}
		if want := "00-" + span.SpanContext().TraceID().String() + "-" + span.SpanContext().SpanID().String() + "-01"; message.Headers["traceparent"] != want {
			t.Fatalf("expected traceparent %s, got %v", want, message.Headers)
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
		if err := channel.QueueBind("full", "insurance-quote-received", exchange, false, nil); err != nil {
			t.Fatalf("bind full queue: %v", err)
		}

		recorder := testsupport.RecordSpans(t)

		err := publisher.PublishQuoteReceived(ctx, received(storedQuote()))

		if err == nil || !strings.Contains(err.Error(), "not confirmed") {
			t.Fatalf("expected not confirmed error, got %v", err)
		}
		if spans := recorder.Ended(); len(spans) != 1 || spans[0].Status().Code != codes.Error || spans[0].Status().Description != err.Error() || len(spans[0].Events()) != 1 {
			t.Fatalf("expected the publish span marked as failed with the error recorded, got %v", spans)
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

		err := publisher.Publish(ctx, "insurance-quote-received", make(chan int))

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

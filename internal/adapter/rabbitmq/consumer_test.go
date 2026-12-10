package rabbitmq_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/adapter/rabbitmq"
	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain"
	"github.com/gabrielparanhosdev/insurance-quote-api/internal/observability"
	"github.com/gabrielparanhosdev/insurance-quote-api/internal/testsupport"
)

const (
	policyQueue      = "insurance-policy-created"
	deadLetterQueue  = "insurance-policy-created.dlq"
	minBackoff       = 10 * time.Millisecond
	disconnectedLog  = "policy consumer disconnected"
	attachedLog      = "policy attached"
	deadLetteredLog  = "insurance-policy-created message dead lettered"
	requeuedLog      = "insurance-policy-created message requeued"
	policyMessageID  = "019b0f6e-5c00-7000-8000-000000000002"
	validPolicyIssue = `{"policy_id": 756969, "quote_id": 22345, "issued_at": "2026-12-08T10:00:00Z"}`
)

type attachment struct {
	quoteID, policyID int64
}

type handler struct {
	mu    sync.Mutex
	calls []attachment
	fail  func(ctx context.Context, call int) error
}

func (h *handler) Execute(ctx context.Context, quoteID, policyID int64) error {
	h.mu.Lock()
	h.calls = append(h.calls, attachment{quoteID: quoteID, policyID: policyID})
	call := len(h.calls)
	h.mu.Unlock()
	if h.fail == nil {
		return nil
	}
	return h.fail(ctx, call)
}

func (h *handler) attachments() []attachment {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.calls)
}

type logRecorder struct {
	mu      sync.Mutex
	records []slog.Record
}

func (r *logRecorder) Enabled(context.Context, slog.Level) bool { return true }

func (r *logRecorder) Handle(_ context.Context, record slog.Record) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.records = append(r.records, record.Clone())
	return nil
}

func (r *logRecorder) WithAttrs([]slog.Attr) slog.Handler { return r }

func (r *logRecorder) WithGroup(string) slog.Handler { return r }

func (r *logRecorder) attr(message, key string) []slog.Value {
	r.mu.Lock()
	defer r.mu.Unlock()
	var values []slog.Value
	for _, record := range r.records {
		if record.Message != message {
			continue
		}
		record.Attrs(func(attr slog.Attr) bool {
			if attr.Key == key {
				values = append(values, attr.Value)
			}
			return true
		})
	}
	return values
}

func (r *logRecorder) texts(message, key string) []string {
	var texts []string
	for _, value := range r.attr(message, key) {
		texts = append(texts, value.String())
	}
	return texts
}

func (r *logRecorder) retries() []time.Duration {
	var delays []time.Duration
	for _, value := range r.attr(disconnectedLog, "retry_in") {
		delays = append(delays, value.Duration())
	}
	return delays
}

func assertLogged(t *testing.T, logs *logRecorder, message string, want map[string]string) {
	t.Helper()
	for key, value := range want {
		if got := logs.texts(message, key); !slices.Equal(got, []string{value}) {
			t.Fatalf("expected %q logged with %s=%s, got %v", message, key, value, got)
		}
	}
}

func runConsumer(t *testing.T, brokerURL string, h *handler, logs *logRecorder, timeout, minimum time.Duration) func() {
	t.Helper()
	consumer := rabbitmq.NewConsumer(brokerURL, timeout, h, slog.New(logs), observability.NewMetrics())
	consumer.SetBackoff(minimum, 4*minimum)
	return startConsumer(t, consumer)
}

func startConsumer(t *testing.T, consumer *rabbitmq.Consumer) func() {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		consumer.Run(ctx)
	}()

	var once sync.Once
	stop := func() {
		once.Do(func() {
			cancel()
			select {
			case <-done:
			case <-time.After(2 * time.Second):
				t.Error("consumer did not stop within 2s")
			}
		})
	}
	t.Cleanup(stop)
	return stop
}

func (b broker) consume(t *testing.T, vhost string, h *handler) (func(), *logRecorder) {
	t.Helper()
	logs := &logRecorder{}
	stop := runConsumer(t, b.url+"/"+vhost, h, logs, timeout, minBackoff)
	b.waitConsuming(t, vhost)
	return stop, logs
}

func (b broker) waitConsuming(t *testing.T, vhost string) {
	t.Helper()
	conn, err := amqp.Dial(b.url + "/" + vhost)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	waitUntil(t, func() bool {
		channel, err := conn.Channel()
		if err != nil {
			return false
		}
		defer channel.Close()
		declared, err := channel.QueueDeclarePassive(policyQueue, true, false, false, false, nil)
		return err == nil && declared.Consumers > 0
	})
}

func (b broker) issuePolicy(t *testing.T, vhost, body string) {
	t.Helper()
	b.issueTracedPolicy(t, vhost, body, nil)
}

func (b broker) issueTracedPolicy(t *testing.T, vhost, body string, headers amqp.Table) {
	t.Helper()
	err := b.channel(t, vhost).PublishWithContext(context.Background(), exchange, policyQueue, false, false, amqp.Publishing{
		ContentType: "application/json",
		MessageId:   policyMessageID,
		Headers:     headers,
		Body:        []byte(body),
	})
	if err != nil {
		t.Fatalf("publish insurance-policy-created: %v", err)
	}
}

func (b broker) pending(t *testing.T, vhost, queue string) int {
	t.Helper()
	declared, err := b.channel(t, vhost).QueueDeclarePassive(queue, true, false, false, false, nil)
	if err != nil {
		t.Fatalf("inspect %s: %v", queue, err)
	}
	return declared.Messages
}

func (b broker) deadLettered(t *testing.T, vhost string) amqp.Delivery {
	t.Helper()
	channel := b.channel(t, vhost)
	var message amqp.Delivery
	waitUntil(t, func() bool {
		var ok bool
		message, ok, _ = channel.Get(deadLetterQueue, true)
		return ok
	})
	return message
}

func TestConsumer(t *testing.T) {
	b := startBroker(t)

	t.Run("declares insurance-policy-created with a dead letter queue", func(t *testing.T) {
		vhost := b.vhost(t)

		b.consume(t, vhost, &handler{})

		declared := b.describe(t, "queues", vhost, policyQueue)
		arguments, _ := declared["arguments"].(map[string]any)
		if declared["type"] != "quorum" || declared["durable"] != true {
			t.Fatalf("expected durable quorum queue %s, got %v", policyQueue, declared)
		}
		wantArguments := map[string]any{
			"x-queue-type":           "quorum",
			"x-dead-letter-exchange": "insurance.events.dlx",
			"x-dead-letter-strategy": "at-least-once",
			"x-overflow":             "reject-publish",
			"x-delivery-limit":       float64(5),
		}
		for key, want := range wantArguments {
			if arguments[key] != want {
				t.Fatalf("expected %s=%v on %s, got %v", key, want, policyQueue, arguments)
			}
		}
		declared = b.describe(t, "exchanges", vhost, "insurance.events.dlx")
		if declared["type"] != "direct" || declared["durable"] != true {
			t.Fatalf("expected durable direct exchange insurance.events.dlx, got %v", declared)
		}
		declared = b.describe(t, "queues", vhost, deadLetterQueue)
		if declared["type"] != "quorum" || declared["durable"] != true {
			t.Fatalf("expected durable quorum queue %s, got %v", deadLetterQueue, declared)
		}
		for _, binding := range []struct{ exchange, queue string }{
			{exchange, policyQueue},
			{"insurance.events.dlx", deadLetterQueue},
		} {
			bindings := b.admin(t, http.MethodGet, "bindings/"+url.PathEscape(vhost)+"/e/"+binding.exchange+"/q/"+binding.queue, "")
			if !strings.Contains(string(bindings), `"routing_key":"insurance-policy-created"`) {
				t.Fatalf("expected %s bound to %s with key insurance-policy-created, got %s", binding.queue, binding.exchange, bindings)
			}
		}
	})

	t.Run("identifies its connection and prefetches ten messages", func(t *testing.T) {
		vhost := b.vhost(t)

		b.consume(t, vhost, &handler{})

		waitUntil(t, func() bool {
			consumers := b.admin(t, http.MethodGet, "consumers/"+url.PathEscape(vhost), "")
			return strings.Contains(string(consumers), `"prefetch_count":10`)
		})
		waitUntil(t, func() bool {
			connections := b.admin(t, http.MethodGet, "vhosts/"+url.PathEscape(vhost)+"/connections", "")
			return strings.Contains(string(connections), `"connection_name":"insurance-quote-api-consumer"`)
		})
	})

	t.Run("attaches the issued policy and acks the message", func(t *testing.T) {
		vhost := b.vhost(t)
		h := &handler{}
		stop, logs := b.consume(t, vhost, h)

		b.issuePolicy(t, vhost, validPolicyIssue)

		waitUntil(t, func() bool { return len(h.attachments()) > 0 })
		stop()
		if got := h.attachments(); !slices.Equal(got, []attachment{{quoteID: 22345, policyID: 756969}}) {
			t.Fatalf("expected policy 756969 attached to quote 22345, got %v", got)
		}
		if pending, dead := b.pending(t, vhost, policyQueue), b.pending(t, vhost, deadLetterQueue); pending != 0 || dead != 0 {
			t.Fatalf("expected the message acked, got %d pending and %d dead lettered", pending, dead)
		}
		assertLogged(t, logs, attachedLog, map[string]string{"msgid": "policy.attached", "message_id": policyMessageID, "quote_id": "22345", "policy_id": "756969"})
	})

	for _, tc := range []struct {
		name  string
		body  string
		fail  error
		calls int
	}{
		{name: "invalid json", body: `{"policy_id":`},
		{name: "missing policy id", body: `{"quote_id": 22345, "issued_at": "2026-12-08T10:00:00Z"}`},
		{name: "missing quote id", body: `{"policy_id": 756969, "issued_at": "2026-12-08T10:00:00Z"}`},
		{name: "missing issued at", body: `{"policy_id": 756969, "quote_id": 22345}`},
		{name: "issued at not rfc 3339", body: `{"policy_id": 756969, "quote_id": 22345, "issued_at": "08/12/2026"}`},
		{name: "zero policy id", body: `{"policy_id": 0, "quote_id": 22345, "issued_at": "2026-12-08T10:00:00Z"}`},
		{name: "zero quote id", body: `{"policy_id": 756969, "quote_id": 0, "issued_at": "2026-12-08T10:00:00Z"}`},
		{name: "unknown quote", body: validPolicyIssue, fail: domain.ErrQuoteNotFound, calls: 1},
		{name: "quote with another policy", body: validPolicyIssue, fail: fmt.Errorf("attach: %w", domain.ErrPolicyAlreadyAttached), calls: 1},
	} {
		t.Run("dead letters "+tc.name, func(t *testing.T) {
			vhost := b.vhost(t)
			h := &handler{fail: func(context.Context, int) error { return tc.fail }}
			_, logs := b.consume(t, vhost, h)

			b.issuePolicy(t, vhost, tc.body)

			message := b.deadLettered(t, vhost)
			if string(message.Body) != tc.body || message.Headers["x-first-death-reason"] != "rejected" {
				t.Fatalf("expected %s rejected into %s, got %s (%v)", tc.body, deadLetterQueue, message.Body, message.Headers["x-first-death-reason"])
			}
			if calls := len(h.attachments()); calls != tc.calls {
				t.Fatalf("expected %d attach calls, got %d", tc.calls, calls)
			}
			want := map[string]string{"msgid": "policy.dead_lettered", "message_id": policyMessageID}
			if tc.calls > 0 {
				want["quote_id"], want["policy_id"] = "22345", "756969"
			}
			assertLogged(t, logs, deadLetteredLog, want)
			if quoteIDs := logs.texts(deadLetteredLog, "quote_id"); tc.calls == 0 && len(quoteIDs) > 0 {
				t.Fatalf("expected no quote_id for a message that was not decoded, got %v", quoteIDs)
			}
			reason := "invalid insurance-policy-created message"
			if tc.fail != nil {
				reason = tc.fail.Error()
			}
			if errs := logs.texts(deadLetteredLog, "error"); len(errs) != 1 || !strings.Contains(errs[0], reason) {
				t.Fatalf("expected the reason %q logged, got %v", reason, errs)
			}
		})
	}

	t.Run("requeues a message whose attach failed for a transient reason", func(t *testing.T) {
		vhost := b.vhost(t)
		h := &handler{fail: func(_ context.Context, call int) error {
			if call == 1 {
				return errors.New("database unavailable")
			}
			return nil
		}}
		stop, logs := b.consume(t, vhost, h)

		b.issuePolicy(t, vhost, validPolicyIssue)

		waitUntil(t, func() bool { return len(h.attachments()) == 2 })
		stop()
		if pending, dead := b.pending(t, vhost, policyQueue), b.pending(t, vhost, deadLetterQueue); pending != 0 || dead != 0 {
			t.Fatalf("expected the retried message acked, got %d pending and %d dead lettered", pending, dead)
		}
		assertLogged(t, logs, requeuedLog, map[string]string{"msgid": "policy.requeued", "message_id": policyMessageID, "quote_id": "22345", "policy_id": "756969"})
	})

	t.Run("dead letters a message that keeps failing after the delivery limit", func(t *testing.T) {
		vhost := b.vhost(t)
		h := &handler{fail: func(context.Context, int) error { return errors.New("database unavailable") }}
		b.consume(t, vhost, h)

		b.issuePolicy(t, vhost, validPolicyIssue)

		message := b.deadLettered(t, vhost)
		if message.Headers["x-first-death-reason"] != "delivery_limit" {
			t.Fatalf("expected death by delivery_limit, got %v", message.Headers)
		}
		if calls := len(h.attachments()); calls != 6 {
			t.Fatalf("expected the first delivery and 5 redeliveries, got %d attach calls", calls)
		}
	})

	t.Run("finishes the message in flight and leaves the rest queued when stopped", func(t *testing.T) {
		vhost := b.vhost(t)
		started, release := make(chan struct{}, 1), make(chan struct{})
		h := &handler{fail: func(ctx context.Context, _ int) error {
			select {
			case started <- struct{}{}:
			default:
			}
			select {
			case <-release:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		}}
		stop, logs := b.consume(t, vhost, h)
		b.issuePolicy(t, vhost, validPolicyIssue)
		b.issuePolicy(t, vhost, validPolicyIssue)
		<-started
		waitUntil(t, func() bool { return b.pending(t, vhost, policyQueue) == 0 })

		stopped := make(chan struct{})
		go func() {
			defer close(stopped)
			stop()
		}()
		time.Sleep(100 * time.Millisecond)
		close(release)
		<-stopped

		if calls := len(h.attachments()); calls != 1 {
			t.Fatalf("expected only the message in flight to be handled, got %d attach calls", calls)
		}
		assertLogged(t, logs, attachedLog, map[string]string{"message_id": policyMessageID})
		waitUntil(t, func() bool { return b.pending(t, vhost, policyQueue) == 1 })
	})

	t.Run("requeues a message that takes longer than the timeout", func(t *testing.T) {
		vhost := b.vhost(t)
		logs := &logRecorder{}
		h := &handler{fail: func(ctx context.Context, _ int) error {
			<-ctx.Done()
			return ctx.Err()
		}}
		runConsumer(t, b.url+"/"+vhost, h, logs, 500*time.Millisecond, minBackoff)
		b.waitConsuming(t, vhost)

		b.issuePolicy(t, vhost, validPolicyIssue)

		waitUntil(t, func() bool { return len(logs.texts(requeuedLog, "error")) > 0 })
		if err := logs.texts(requeuedLog, "error")[0]; !strings.Contains(err, context.DeadlineExceeded.Error()) {
			t.Fatalf("expected the attach to time out, got %s", err)
		}
	})

	t.Run("retries with growing backoff and starts over once connected", func(t *testing.T) {
		vhost := vhostName(t)
		logs := &logRecorder{}
		h := &handler{}
		runConsumer(t, b.url+"/"+vhost, h, logs, timeout, minBackoff)
		waitUntil(t, func() bool { return len(logs.retries()) >= 4 })

		b.vhost(t)
		b.waitConsuming(t, vhost)
		before := len(logs.retries())
		b.run(t, "rabbitmqctl", "close_all_connections", "--vhost", vhost, "test")
		waitUntil(t, func() bool { return len(logs.retries()) > before })
		b.waitConsuming(t, vhost)
		b.issuePolicy(t, vhost, validPolicyIssue)

		waitUntil(t, func() bool { return len(h.attachments()) == 1 })
		retries := logs.retries()
		if want := []time.Duration{minBackoff, 2 * minBackoff, 4 * minBackoff, 4 * minBackoff}; !slices.Equal(retries[:4], want) {
			t.Fatalf("expected retries %v, got %v", want, retries[:4])
		}
		if retries[before] != minBackoff {
			t.Fatalf("expected the backoff to start over at %v after connecting, got %v", minBackoff, retries[before])
		}
		for _, err := range logs.attr(disconnectedLog, "error")[:before] {
			if !strings.Contains(err.String(), "dial") {
				t.Fatalf("expected dial errors while the vhost was missing, got %v", err)
			}
		}
	})

	t.Run("a conflicting topology is retried until it is fixed", func(t *testing.T) {
		vhost := b.vhost(t)
		if _, err := b.channel(t, vhost).QueueDeclare(policyQueue, true, false, false, false, nil); err != nil {
			t.Fatalf("declare conflicting queue: %v", err)
		}
		logs := &logRecorder{}
		runConsumer(t, b.url+"/"+vhost, &handler{}, logs, timeout, minBackoff)
		waitUntil(t, func() bool { return len(logs.retries()) >= 2 })

		b.admin(t, http.MethodDelete, "queues/"+url.PathEscape(vhost)+"/"+policyQueue, "")

		b.waitConsuming(t, vhost)
		if err := logs.attr(disconnectedLog, "error")[0].String(); !strings.Contains(err, "subscribe") || logs.texts(disconnectedLog, "msgid")[0] != "policy.consumer.disconnected" {
			t.Fatalf("expected subscribe error, got %s", err)
		}
	})

	for _, tc := range []struct {
		name   string
		body   string
		status codes.Code
	}{
		{name: "continues the trace of an attached policy", body: validPolicyIssue, status: codes.Unset},
		{name: "marks a dead lettered policy as failed", body: `{"policy_id":`, status: codes.Error},
	} {
		t.Run(tc.name, func(t *testing.T) {
			recorder := testsupport.RecordSpans(t)
			vhost := b.vhost(t)
			stop, _ := b.consume(t, vhost, &handler{})

			b.issueTracedPolicy(t, vhost, tc.body, amqp.Table{"traceparent": "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"})
			waitUntil(t, func() bool { return len(recorder.Ended()) == 1 })
			stop()

			span := recorder.Ended()[0]
			if span.Name() != "process insurance-policy-created" || span.SpanKind() != trace.SpanKindConsumer || span.Status().Code != tc.status {
				t.Fatalf("expected a process insurance-policy-created consumer span with status %v, got %q kind %v status %v", tc.status, span.Name(), span.SpanKind(), span.Status())
			}
			if span.SpanContext().TraceID().String() != "4bf92f3577b34da6a3ce929d0e0e4736" || span.Parent().SpanID().String() != "00f067aa0ba902b7" {
				t.Fatalf("expected the span under the trace of the message, got trace %s parent %s", span.SpanContext().TraceID(), span.Parent().SpanID())
			}
			for key, want := range map[attribute.Key]string{
				"messaging.system.name":      "rabbitmq",
				"messaging.operation.type":   "process",
				"messaging.operation.name":   "process",
				"messaging.destination.name": policyQueue,
				"messaging.message.id":       policyMessageID,
			} {
				if got, _ := testsupport.SpanAttribute(span, key); got.AsString() != want {
					t.Errorf("expected %s = %q, got %q", key, want, got.AsString())
				}
			}
		})
	}

	t.Run("counts every message by outcome", func(t *testing.T) {
		vhost := b.vhost(t)
		h := &handler{fail: func(_ context.Context, call int) error {
			if call == 2 {
				return errors.New("database unavailable")
			}
			return nil
		}}
		metrics := observability.NewMetrics()
		consumer := rabbitmq.NewConsumer(b.url+"/"+vhost, timeout, h, slog.New(&logRecorder{}), metrics)
		startConsumer(t, consumer)
		b.waitConsuming(t, vhost)

		b.issuePolicy(t, vhost, validPolicyIssue)
		waitUntil(t, func() bool { return len(h.attachments()) == 1 })
		b.issuePolicy(t, vhost, `{"policy_id":`)
		waitUntil(t, func() bool { return b.pending(t, vhost, deadLetterQueue) == 1 })
		b.issuePolicy(t, vhost, validPolicyIssue)
		waitUntil(t, func() bool { return len(h.attachments()) == 3 })

		recorder := httptest.NewRecorder()
		metrics.Handler().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/metrics", nil))
		for _, want := range []string{
			`policy_issued_messages_total{outcome="attached"} 2`,
			`policy_issued_messages_total{outcome="dead_lettered"} 1`,
			`policy_issued_messages_total{outcome="requeued"} 1`,
		} {
			if !strings.Contains(recorder.Body.String(), want+"\n") {
				t.Errorf("expected %q in:\n%s", want, recorder.Body)
			}
		}
	})

	t.Run("is ready once subscribed and stays ready while reconnecting", func(t *testing.T) {
		vhost := b.vhost(t)
		if _, err := b.channel(t, vhost).QueueDeclare(policyQueue, true, false, false, false, nil); err != nil {
			t.Fatalf("declare conflicting queue: %v", err)
		}
		logs := &logRecorder{}
		consumer := rabbitmq.NewConsumer(b.url+"/"+vhost, timeout, &handler{}, slog.New(logs), observability.NewMetrics())
		consumer.SetBackoff(minBackoff, 4*minBackoff)
		startConsumer(t, consumer)
		waitUntil(t, func() bool { return len(logs.retries()) > 0 })

		if err := consumer.Ready(context.Background()); err == nil {
			t.Fatal("expected the consumer not ready while it cannot subscribe")
		}

		b.admin(t, http.MethodDelete, "queues/"+url.PathEscape(vhost)+"/"+policyQueue, "")
		waitUntil(t, func() bool { return consumer.Ready(context.Background()) == nil })
		before := len(logs.retries())
		b.admin(t, http.MethodDelete, "vhosts/"+url.PathEscape(vhost), "")
		waitUntil(t, func() bool { return len(logs.retries()) > before+1 })

		if err := consumer.Ready(context.Background()); err != nil {
			t.Fatalf("expected the consumer still ready while it reconnects, got %v", err)
		}
	})

	t.Run("stops while consuming without reporting a disconnect", func(t *testing.T) {
		vhost := b.vhost(t)
		logs := &logRecorder{}
		stop := runConsumer(t, b.url+"/"+vhost, &handler{}, logs, timeout, minBackoff)
		b.waitConsuming(t, vhost)

		stop()

		if retries := logs.retries(); len(retries) != 0 {
			t.Fatalf("expected a quiet shutdown, got retries %v", retries)
		}
	})

	t.Run("waits the backoff before retrying and stops while waiting", func(t *testing.T) {
		logs := &logRecorder{}
		stop := runConsumer(t, "amqp://quotes:quotes@127.0.0.1:1/", &handler{}, logs, timeout, time.Hour)
		waitUntil(t, func() bool { return len(logs.retries()) > 0 })
		time.Sleep(100 * time.Millisecond)

		stop()

		if retries := logs.retries(); len(retries) != 1 {
			t.Fatalf("expected a single attempt while waiting an hour, got retries %v", retries)
		}
	})
}

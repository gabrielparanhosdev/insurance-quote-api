package rabbitmq

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync/atomic"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
	"go.opentelemetry.io/otel"
	semconv "go.opentelemetry.io/otel/semconv/v1.45.0"
	"go.opentelemetry.io/otel/trace"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain"
	"github.com/gabrielparanhosdev/insurance-quote-api/internal/observability"
)

const (
	consumerConnectionName = "insurance-quote-api-consumer"
	prefetchCount          = 10
	defaultMinBackoff      = time.Second
	defaultMaxBackoff      = 30 * time.Second
)

var (
	errConnectionLost = errors.New("connection lost")
	errNotSubscribed  = errors.New("policy consumer has not subscribed yet")
)

type PolicyIssuedHandler interface {
	Execute(ctx context.Context, quoteID, policyID int64) error
}

type Consumer struct {
	url        string
	timeout    time.Duration
	handler    PolicyIssuedHandler
	logger     *slog.Logger
	metrics    *observability.Metrics
	minBackoff time.Duration
	maxBackoff time.Duration
	subscribed atomic.Bool
}

func NewConsumer(url string, timeout time.Duration, handler PolicyIssuedHandler, logger *slog.Logger, metrics *observability.Metrics) *Consumer {
	return &Consumer{
		url:        url,
		timeout:    timeout,
		handler:    handler,
		logger:     logger,
		metrics:    metrics,
		minBackoff: defaultMinBackoff,
		maxBackoff: defaultMaxBackoff,
	}
}

func (c *Consumer) Run(ctx context.Context) {
	backoff := c.minBackoff
	for {
		subscribed, err := c.consume(ctx)
		if ctx.Err() != nil {
			return
		}
		if subscribed {
			backoff = c.minBackoff
		}
		c.logger.ErrorContext(ctx, "policy consumer disconnected", observability.MsgID("policy.consumer.disconnected"), "error", err, "retry_in", backoff)

		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		backoff = min(backoff*2, c.maxBackoff)
	}
}

func (c *Consumer) Ready(context.Context) error {
	if !c.subscribed.Load() {
		return errNotSubscribed
	}
	return nil
}

func (c *Consumer) consume(ctx context.Context) (subscribed bool, err error) {
	conn, err := dial(c.url, consumerConnectionName, c.timeout)
	if err != nil {
		return false, err
	}
	defer conn.Close()

	deliveries, err := subscribe(ctx, conn)
	if err != nil {
		return false, fmt.Errorf("subscribe: %w", err)
	}
	c.subscribed.Store(true)
	for delivery := range deliveries {
		if ctx.Err() != nil {
			break
		}
		c.handle(ctx, delivery)
	}
	return true, errConnectionLost
}

func subscribe(ctx context.Context, conn *amqp.Connection) (<-chan amqp.Delivery, error) {
	channel, err := conn.Channel()
	if err == nil {
		err = declarePolicyIssuedTopology(channel)
	}
	if err == nil {
		err = channel.Qos(prefetchCount, 0, false)
	}
	if err != nil {
		return nil, err
	}
	return channel.ConsumeWithContext(ctx, policyIssued, "", false, false, false, false, nil)
}

func (c *Consumer) handle(ctx context.Context, delivery amqp.Delivery) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), c.timeout)
	defer cancel()
	ctx, span := tracer().Start(otel.GetTextMapPropagator().Extract(ctx, headerCarrier(delivery.Headers)), "process "+policyIssued,
		trace.WithSpanKind(trace.SpanKindConsumer),
		trace.WithAttributes(
			semconv.MessagingSystemNameRabbitMQ,
			semconv.MessagingOperationTypeProcess,
			semconv.MessagingOperationName("process"),
			semconv.MessagingDestinationName(policyIssued),
			semconv.MessagingMessageID(delivery.MessageId),
		),
	)

	attrs := []any{"message_id", delivery.MessageId}
	message, err := decodePolicyIssued(delivery.Body)
	defer func() { endSpan(span, err) }()
	if err == nil {
		attrs = append(attrs, "quote_id", message.QuoteID, "policy_id", message.PolicyID, "issued_at", message.IssuedAt)
		err = c.handler.Execute(ctx, message.QuoteID, message.PolicyID)
	}

	switch {
	case err == nil:
		c.logger.InfoContext(ctx, "policy attached", append(attrs, observability.MsgID("policy.attached"))...)
		c.metrics.CountPolicyMessage(observability.PolicyAttached)
		_ = delivery.Ack(false)
	case rejected(err):
		c.logger.WarnContext(ctx, "insurance-policy-created message dead lettered", append(attrs, observability.MsgID("policy.dead_lettered"), "error", err)...)
		c.metrics.CountPolicyMessage(observability.PolicyDeadLettered)
		_ = delivery.Reject(false)
	default:
		c.logger.ErrorContext(ctx, "insurance-policy-created message requeued", append(attrs, observability.MsgID("policy.requeued"), "error", err)...)
		c.metrics.CountPolicyMessage(observability.PolicyRequeued)
		_ = delivery.Reject(true)
	}
}

func rejected(err error) bool {
	return errors.Is(err, errInvalidMessage) ||
		errors.Is(err, domain.ErrQuoteNotFound) ||
		errors.Is(err, domain.ErrPolicyAlreadyAttached)
}

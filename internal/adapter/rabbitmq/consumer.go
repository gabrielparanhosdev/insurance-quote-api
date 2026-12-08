package rabbitmq

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain"
)

const (
	consumerConnectionName = "insurance-quote-api-consumer"
	policyIssued           = "policy.issued"
	deadLetterExchange     = "insurance.events.dlx"
	deadLetterQueue        = "policy.issued.dlq"
	deliveryLimit          = 5
	prefetchCount          = 10
	firstRetry             = time.Second
	slowestRetry           = 30 * time.Second
)

var errConnectionLost = errors.New("connection lost")

type PolicyIssuedHandler interface {
	Execute(ctx context.Context, quoteID, policyID int64) error
}

type Consumer struct {
	url        string
	timeout    time.Duration
	handler    PolicyIssuedHandler
	logger     *slog.Logger
	minBackoff time.Duration
	maxBackoff time.Duration
}

func NewConsumer(url string, timeout time.Duration, handler PolicyIssuedHandler, logger *slog.Logger) *Consumer {
	return &Consumer{
		url:        url,
		timeout:    timeout,
		handler:    handler,
		logger:     logger,
		minBackoff: firstRetry,
		maxBackoff: slowestRetry,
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
		c.logger.ErrorContext(ctx, "policy consumer disconnected", "error", err, "retry_in", backoff)

		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		backoff = min(backoff*2, c.maxBackoff)
	}
}

func (c *Consumer) consume(ctx context.Context) (bool, error) {
	conn, err := dial(c.url, consumerConnectionName, c.timeout)
	if err != nil {
		return false, err
	}
	defer conn.Close()

	deliveries, err := subscribe(ctx, conn)
	if err != nil {
		return false, fmt.Errorf("subscribe: %w", err)
	}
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
		err = declarePolicyTopology(channel)
	}
	if err != nil {
		return nil, err
	}
	return channel.ConsumeWithContext(ctx, policyIssued, "", false, false, false, false, nil)
}

func declarePolicyTopology(channel *amqp.Channel) error {
	return declare(
		func() error { return declareExchange(channel, exchangeName, amqp.ExchangeTopic) },
		func() error { return declareExchange(channel, deadLetterExchange, amqp.ExchangeDirect) },
		func() error { return declareQuorumQueue(channel, deadLetterQueue, nil) },
		func() error { return channel.QueueBind(deadLetterQueue, policyIssued, deadLetterExchange, false, nil) },
		func() error {
			return declareQuorumQueue(channel, policyIssued, amqp.Table{
				"x-dead-letter-exchange": deadLetterExchange,
				"x-dead-letter-strategy": "at-least-once",
				amqp.QueueOverflowArg:    amqp.QueueOverflowRejectPublish,
				"x-delivery-limit":       deliveryLimit,
			})
		},
		func() error { return channel.QueueBind(policyIssued, policyIssued, exchangeName, false, nil) },
		func() error { return channel.Qos(prefetchCount, 0, false) },
	)
}

func (c *Consumer) handle(ctx context.Context, delivery amqp.Delivery) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), c.timeout)
	defer cancel()

	attrs := []any{"message_id", delivery.MessageId}
	message, err := decodePolicyIssued(delivery.Body)
	if err == nil {
		attrs = append(attrs, "quote_id", message.QuoteID, "policy_id", message.PolicyID, "issued_at", message.IssuedAt)
		err = c.handler.Execute(ctx, message.QuoteID, message.PolicyID)
	}

	switch {
	case err == nil:
		c.logger.InfoContext(ctx, "policy attached", attrs...)
		_ = delivery.Ack(false)
	case rejected(err):
		c.logger.WarnContext(ctx, "policy.issued dead lettered", append(attrs, "error", err)...)
		_ = delivery.Reject(false)
	default:
		c.logger.ErrorContext(ctx, "policy.issued requeued", append(attrs, "error", err)...)
		_ = delivery.Reject(true)
	}
}

func rejected(err error) bool {
	return errors.Is(err, errInvalidMessage) ||
		errors.Is(err, domain.ErrQuoteNotFound) ||
		errors.Is(err, domain.ErrPolicyAlreadyAttached)
}

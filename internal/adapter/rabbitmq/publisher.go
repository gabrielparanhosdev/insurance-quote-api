package rabbitmq

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain"
)

const (
	connectionName = "insurance-quote-api"
	exchangeName   = "insurance.events"
	quoteReceived  = "quote.received"
)

var errNotConfirmed = errors.New("broker refused the message")

type Publisher struct {
	url     string
	timeout time.Duration
	mu      sync.Mutex
	conn    *amqp.Connection
	channel *amqp.Channel
}

type envelope struct {
	id         string
	eventType  string
	occurredAt time.Time
	payload    any
}

func NewPublisher(url string, timeout time.Duration) (*Publisher, error) {
	p := &Publisher{url: url, timeout: timeout}
	if err := p.connect(); err != nil {
		return nil, err
	}
	return p, nil
}

func (p *Publisher) PublishQuoteReceived(ctx context.Context, event domain.QuoteReceived) error {
	return p.publish(ctx, envelope{
		id:         event.ID,
		eventType:  quoteReceived,
		occurredAt: event.OccurredAt,
		payload:    newQuoteMessage(event.Quote),
	})
}

func (p *Publisher) Close() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.conn.Close()
}

func (p *Publisher) connect() error {
	properties := amqp.NewConnectionProperties()
	properties.SetClientConnectionName(connectionName)
	conn, err := amqp.DialConfig(p.url, amqp.Config{
		Dial:       amqp.DefaultDial(p.timeout),
		Properties: properties,
	})
	if err != nil {
		return fmt.Errorf("dial: %w", err)
	}

	channel, err := conn.Channel()
	if err == nil {
		err = declareTopology(channel)
	}
	if err != nil {
		_ = conn.Close()
		return fmt.Errorf("declare topology: %w", err)
	}

	p.conn, p.channel = conn, channel
	return nil
}

func declareTopology(channel *amqp.Channel) error {
	steps := []func() error{
		func() error { return channel.Confirm(false) },
		func() error {
			return channel.ExchangeDeclare(exchangeName, amqp.ExchangeTopic, true, false, false, false, nil)
		},
		func() error {
			_, err := channel.QueueDeclare(quoteReceived, true, false, false, false, amqp.Table{
				amqp.QueueTypeArg: amqp.QueueTypeQuorum,
			})
			return err
		},
		func() error { return channel.QueueBind(quoteReceived, quoteReceived, exchangeName, false, nil) },
	}
	for _, step := range steps {
		if err := step(); err != nil {
			return err
		}
	}
	return nil
}

func (p *Publisher) publish(ctx context.Context, message envelope) error {
	body, err := json.Marshal(message.payload)
	if err != nil {
		return fmt.Errorf("encode: %w", err)
	}

	ctx, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()

	confirmation, err := p.send(ctx, message, body)
	if err != nil {
		return err
	}

	acked, err := confirmation.WaitContext(ctx)
	if err != nil || !acked {
		return fmt.Errorf("not confirmed: %w", cmp.Or(err, errNotConfirmed))
	}
	return nil
}

func (p *Publisher) send(ctx context.Context, message envelope, body []byte) (*amqp.DeferredConfirmation, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if err := p.ensureConnected(); err != nil {
		return nil, err
	}

	confirmation, err := p.channel.PublishWithDeferredConfirmWithContext(ctx, exchangeName, message.eventType, false, false, amqp.Publishing{
		ContentType:  "application/json",
		DeliveryMode: amqp.Persistent,
		MessageId:    message.id,
		Type:         message.eventType,
		Timestamp:    message.occurredAt,
		Body:         body,
	})
	if err != nil {
		return nil, fmt.Errorf("send: %w", err)
	}
	return confirmation, nil
}

func (p *Publisher) ensureConnected() error {
	if !p.channel.IsClosed() {
		return nil
	}
	_ = p.conn.Close()
	if err := p.connect(); err != nil {
		return fmt.Errorf("reconnect: %w", err)
	}
	return nil
}

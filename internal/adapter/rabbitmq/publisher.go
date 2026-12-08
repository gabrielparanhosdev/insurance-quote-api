package rabbitmq

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"
	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain"
)

const (
	connectionName = "insurance-quote-api"
	exchangeName   = "insurance.events"
	quoteReceived  = "quote.received"
	dialTimeout    = 5 * time.Second
)

var errNotConfirmed = errors.New("broker refused the message")

type Publisher struct {
	url     string
	mu      sync.Mutex
	conn    *amqp.Connection
	channel *amqp.Channel
}

func NewPublisher(url string) (*Publisher, error) {
	p := &Publisher{url: url}
	if err := p.connect(); err != nil {
		return nil, err
	}
	return p, nil
}

func (p *Publisher) PublishQuoteReceived(ctx context.Context, quote domain.Quote) error {
	return p.publish(ctx, quoteReceived, newQuoteMessage(quote))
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
		Dial:       amqp.DefaultDial(dialTimeout),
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

func (p *Publisher) publish(ctx context.Context, eventType string, payload any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("encode %s: %w", eventType, err)
	}

	confirmation, err := p.send(ctx, eventType, body)
	if err != nil {
		return err
	}

	acked, err := confirmation.WaitContext(ctx)
	if err != nil || !acked {
		return fmt.Errorf("publish %s: not confirmed: %w", eventType, cmp.Or(err, errNotConfirmed))
	}
	return nil
}

func (p *Publisher) send(ctx context.Context, eventType string, body []byte) (*amqp.DeferredConfirmation, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.channel.IsClosed() {
		_ = p.conn.Close()
		if err := p.connect(); err != nil {
			return nil, fmt.Errorf("publish %s: reconnect: %w", eventType, err)
		}
	}

	confirmation, err := p.channel.PublishWithDeferredConfirmWithContext(ctx, exchangeName, eventType, false, false, amqp.Publishing{
		ContentType:  "application/json",
		DeliveryMode: amqp.Persistent,
		MessageId:    uuid.NewString(),
		Type:         eventType,
		Timestamp:    time.Now().UTC(),
		Body:         body,
	})
	if err != nil {
		return nil, fmt.Errorf("publish %s: %w", eventType, err)
	}
	return confirmation, nil
}

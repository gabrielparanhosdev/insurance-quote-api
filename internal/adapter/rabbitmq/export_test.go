package rabbitmq

import (
	"context"
	"time"
)

func (p *Publisher) Disconnected() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.channel.IsClosed()
}

func (p *Publisher) Publish(ctx context.Context, eventType string, payload any) error {
	return p.publish(ctx, envelope{eventType: eventType, payload: payload})
}

func (c *Consumer) SetBackoff(minimum, maximum time.Duration) {
	c.minBackoff, c.maxBackoff = minimum, maximum
}

package rabbitmq

import "context"

func (p *Publisher) Disconnected() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.channel.IsClosed()
}

func (p *Publisher) Publish(ctx context.Context, eventType string, payload any) error {
	return p.publish(ctx, envelope{eventType: eventType, payload: payload})
}

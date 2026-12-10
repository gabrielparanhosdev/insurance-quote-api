package rabbitmq

import (
	"maps"

	amqp "github.com/rabbitmq/amqp091-go"
)

const (
	eventsExchange     = "insurance.events"
	deadLetterExchange = "insurance.events.dlx"
	quoteReceived      = "insurance-quote-received"
	policyIssued       = "insurance-policy-created"
	deadLetterQueue    = "insurance-policy-created.dlq"
	deliveryLimit      = 5
)

func declareQuoteReceivedTopology(channel *amqp.Channel) error {
	return declare(
		func() error { return declareExchange(channel, eventsExchange, amqp.ExchangeTopic) },
		func() error { return declareQuorumQueue(channel, quoteReceived, nil) },
		func() error { return channel.QueueBind(quoteReceived, quoteReceived, eventsExchange, false, nil) },
	)
}

func declarePolicyIssuedTopology(channel *amqp.Channel) error {
	return declare(
		func() error { return declareExchange(channel, eventsExchange, amqp.ExchangeTopic) },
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
		func() error { return channel.QueueBind(policyIssued, policyIssued, eventsExchange, false, nil) },
	)
}

func declare(steps ...func() error) error {
	for _, step := range steps {
		if err := step(); err != nil {
			return err
		}
	}
	return nil
}

func declareExchange(channel *amqp.Channel, name, kind string) error {
	return channel.ExchangeDeclare(name, kind, true, false, false, false, nil)
}

func declareQuorumQueue(channel *amqp.Channel, name string, arguments amqp.Table) error {
	table := amqp.Table{amqp.QueueTypeArg: amqp.QueueTypeQuorum}
	maps.Copy(table, arguments)
	_, err := channel.QueueDeclare(name, true, false, false, false, table)
	return err
}

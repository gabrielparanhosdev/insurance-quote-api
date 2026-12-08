package rabbitmq

import (
	"fmt"
	"maps"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
)

func dial(url, name string, timeout time.Duration) (*amqp.Connection, error) {
	properties := amqp.NewConnectionProperties()
	properties.SetClientConnectionName(name)
	conn, err := amqp.DialConfig(url, amqp.Config{
		Dial:       amqp.DefaultDial(timeout),
		Properties: properties,
	})
	if err != nil {
		return nil, fmt.Errorf("dial: %w", err)
	}
	return conn, nil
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

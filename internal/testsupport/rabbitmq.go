package testsupport

import (
	"context"
	"testing"

	"github.com/testcontainers/testcontainers-go"
	tcrabbitmq "github.com/testcontainers/testcontainers-go/modules/rabbitmq"
)

const rabbitmqImage = "rabbitmq:4.4.1-management-alpine"

func StartRabbitMQ(t testing.TB) *tcrabbitmq.RabbitMQContainer {
	t.Helper()
	SkipWithoutDocker(t)

	container, err := tcrabbitmq.Run(context.Background(), rabbitmqImage,
		tcrabbitmq.WithAdminUsername("quotes"),
		tcrabbitmq.WithAdminPassword("quotes"),
	)
	testcontainers.CleanupContainer(t, container)
	if err != nil {
		t.Fatalf("start rabbitmq: %v", err)
	}
	return container
}

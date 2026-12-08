package rabbitmq_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
	"github.com/testcontainers/testcontainers-go"
	tcrabbitmq "github.com/testcontainers/testcontainers-go/modules/rabbitmq"
)

const (
	rabbitmqImage = "rabbitmq:4.4.1-management-alpine"
	exchange      = "insurance.events"
	timeout       = 5 * time.Second
)

type broker struct {
	container *tcrabbitmq.RabbitMQContainer
	url       string
	adminURL  string
}

func startBroker(t *testing.T) broker {
	t.Helper()
	if testing.Short() {
		t.Skip("integration test needs Docker; skipped with -short")
	}
	ctx := context.Background()

	container, err := tcrabbitmq.Run(ctx, rabbitmqImage,
		tcrabbitmq.WithAdminUsername("quotes"),
		tcrabbitmq.WithAdminPassword("quotes"),
	)
	testcontainers.CleanupContainer(t, container)
	if err != nil {
		t.Fatalf("start rabbitmq: %v", err)
	}
	url, err := container.AmqpURL(ctx)
	if err != nil {
		t.Fatalf("amqp url: %v", err)
	}
	adminURL, err := container.HttpURL(ctx)
	if err != nil {
		t.Fatalf("management url: %v", err)
	}
	return broker{container: container, url: url, adminURL: adminURL}
}

func (b broker) admin(t *testing.T, method, path, body string) []byte {
	t.Helper()
	request, err := http.NewRequest(method, b.adminURL+"/api/"+path, strings.NewReader(body))
	if err != nil {
		t.Fatalf("management request: %v", err)
	}
	request.SetBasicAuth("quotes", "quotes")
	request.Header.Set("Content-Type", "application/json")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer response.Body.Close()
	payload, _ := io.ReadAll(response.Body)
	if response.StatusCode >= 300 {
		t.Fatalf("%s %s = %d: %s", method, path, response.StatusCode, payload)
	}
	return payload
}

func (b broker) describe(t *testing.T, kind, vhost, name string) map[string]any {
	t.Helper()
	var resource map[string]any
	if err := json.Unmarshal(b.admin(t, http.MethodGet, kind+"/"+url.PathEscape(vhost)+"/"+url.PathEscape(name), ""), &resource); err != nil {
		t.Fatalf("decode %s %s: %v", kind, name, err)
	}
	return resource
}

func (b broker) run(t *testing.T, cmd ...string) string {
	t.Helper()
	code, reader, err := b.container.Exec(context.Background(), cmd)
	if err != nil {
		t.Fatalf("%v: %v", cmd, err)
	}
	output, _ := io.ReadAll(reader)
	if code != 0 {
		t.Fatalf("%v exited with %d: %s", cmd, code, output)
	}
	return string(output)
}

func vhostName(t *testing.T) string {
	return strings.NewReplacer("/", "-", " ", "-").Replace(t.Name())
}

func (b broker) vhost(t *testing.T) string {
	t.Helper()
	name := vhostName(t)
	b.admin(t, http.MethodPut, "vhosts/"+url.PathEscape(name), "")
	b.admin(t, http.MethodPut, "permissions/"+url.PathEscape(name)+"/quotes", `{"configure":".*","write":".*","read":".*"}`)
	return name
}

func (b broker) channel(t *testing.T, vhost string) *amqp.Channel {
	t.Helper()
	conn, err := amqp.Dial(b.url + "/" + vhost)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	channel, err := conn.Channel()
	if err != nil {
		t.Fatalf("channel: %v", err)
	}
	return channel
}

func waitUntil(t *testing.T, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !condition() {
		if time.Now().After(deadline) {
			t.Fatal("condition not met within 10s")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

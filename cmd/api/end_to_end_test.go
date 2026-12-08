package main

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/testsupport"
)

const (
	redisImage    = "redis:8.8.5-alpine"
	wiremockImage = "wiremock/wiremock:3.13.2"
	startTimeout  = 30 * time.Second
)

type api struct {
	baseURL string
	stop    func() error
}

func startRedis(t *testing.T) string {
	t.Helper()
	ctx := context.Background()
	container, err := testcontainers.Run(ctx, redisImage,
		testcontainers.WithExposedPorts("6379/tcp"),
		testcontainers.WithWaitStrategy(wait.ForListeningPort("6379/tcp")),
	)
	testcontainers.CleanupContainer(t, container)
	if err != nil {
		t.Fatalf("start redis: %v", err)
	}
	addr, err := container.PortEndpoint(ctx, "6379/tcp", "")
	if err != nil {
		t.Fatalf("redis address: %v", err)
	}
	return addr
}

func startCatalog(t *testing.T) string {
	t.Helper()
	ctx := context.Background()
	mocks := testsupport.ProjectPath(t, "mocks", "catalog")
	container, err := testcontainers.Run(ctx, wiremockImage,
		testcontainers.WithExposedPorts("8080/tcp"),
		testcontainers.WithFiles(
			testcontainers.ContainerFile{HostFilePath: mocks + "/mappings", ContainerFilePath: "/home/wiremock/mappings", FileMode: 0o755},
			testcontainers.ContainerFile{HostFilePath: mocks + "/__files", ContainerFilePath: "/home/wiremock/__files", FileMode: 0o755},
		),
		testcontainers.WithWaitStrategy(wait.ForHTTP("/__admin/health").WithPort("8080/tcp")),
	)
	testcontainers.CleanupContainer(t, container)
	if err != nil {
		t.Fatalf("start catalog: %v", err)
	}
	url, err := container.PortEndpoint(ctx, "8080/tcp", "http")
	if err != nil {
		t.Fatalf("catalog url: %v", err)
	}
	return url
}

func freePort(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("find a free port: %v", err)
	}
	defer listener.Close()
	return strconv.Itoa(listener.Addr().(*net.TCPAddr).Port)
}

func startAPI(t *testing.T) api {
	t.Helper()
	testsupport.SkipWithoutDocker(t)
	broker := testsupport.StartRabbitMQ(t)
	rabbitmqURL, err := broker.AmqpURL(context.Background())
	if err != nil {
		t.Fatalf("amqp url: %v", err)
	}
	port := freePort(t)
	t.Setenv("PORT", port)
	t.Setenv("API_DOCS_DIR", testsupport.ProjectPath(t, "api"))
	t.Setenv("CATALOG_URL", startCatalog(t))
	t.Setenv("REDIS_ADDR", startRedis(t))
	t.Setenv("DATABASE_URL", testsupport.StartPostgres(t))
	t.Setenv("RABBITMQ_URL", rabbitmqURL)
	t.Setenv("OUTBOX_POLL_INTERVAL", "100ms")

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	var runErr error
	go func() {
		defer close(done)
		runErr = run(ctx, slog.New(slog.NewJSONHandler(t.Output(), nil)))
	}()
	started := api{
		baseURL: "http://127.0.0.1:" + port,
		stop: sync.OnceValue(func() error {
			cancel()
			<-done
			return runErr
		}),
	}
	t.Cleanup(func() {
		if err := started.stop(); err != nil {
			t.Errorf("api stopped with error: %v", err)
		}
	})

	deadline := time.After(startTimeout)
	for !started.healthy() {
		select {
		case <-done:
			t.Fatalf("api stopped before answering /health: %v", runErr)
		case <-deadline:
			t.Fatalf("api not healthy within %s", startTimeout)
		case <-time.After(50 * time.Millisecond):
		}
	}
	return started
}

func (a api) healthy() bool {
	response, err := http.Get(a.baseURL + "/health")
	if err != nil {
		return false
	}
	defer response.Body.Close()
	return response.StatusCode == http.StatusOK
}

func TestEndToEnd(t *testing.T) {
	api := startAPI(t)

	t.Run("stops cleanly when the context is canceled", func(t *testing.T) {
		if err := api.stop(); err != nil {
			t.Fatalf("expected a clean stop, got %v", err)
		}
		if api.healthy() {
			t.Fatal("expected the server to be closed after stopping")
		}
	})
}

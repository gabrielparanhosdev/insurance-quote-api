package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/extra/redisotel/v9"
	"github.com/redis/go-redis/v9"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/adapter/catalog"
	"github.com/gabrielparanhosdev/insurance-quote-api/internal/adapter/httpapi"
	"github.com/gabrielparanhosdev/insurance-quote-api/internal/adapter/postgres"
	"github.com/gabrielparanhosdev/insurance-quote-api/internal/adapter/rabbitmq"
	"github.com/gabrielparanhosdev/insurance-quote-api/internal/application"
	"github.com/gabrielparanhosdev/insurance-quote-api/internal/config"
	"github.com/gabrielparanhosdev/insurance-quote-api/internal/observability"
)

const (
	appName             = "insurance-quote-api"
	readHeaderTimeout   = 5 * time.Second
	readTimeout         = 10 * time.Second
	writeTimeout        = 15 * time.Second
	idleTimeout         = 60 * time.Second
	shutdownTimeout     = 10 * time.Second
	databasePingTimeout = 5 * time.Second
)

func main() {
	logger := observability.NewLogger(os.Stdout, appName)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)

	err := run(ctx, logger)
	stop()
	if err != nil {
		logger.Log(context.Background(), observability.LevelCritical, "server stopped with error", observability.MsgID("server.failed"), "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, logger *slog.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("config: %w", err)
	}

	shutdownTracing, err := observability.SetupTracing(ctx, appName, logger)
	if err != nil {
		return fmt.Errorf("tracing: %w", err)
	}
	defer flushTraces(shutdownTracing, logger)

	docs, err := openDocs(cfg.DocsDir)
	if err != nil {
		return err
	}

	pool, err := newDatabasePool(cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	publisher, err := rabbitmq.NewPublisher(cfg.RabbitMQURL, cfg.RabbitMQTimeout)
	if err != nil {
		return fmt.Errorf("rabbitmq: %w", err)
	}
	defer publisher.Close()

	redisClient, err := newRedisClient(cfg)
	if err != nil {
		return err
	}
	defer redisClient.Close()

	productCatalog := newCatalog(cfg, redisClient, logger)
	quotes := postgres.NewQuoteRepository(pool)
	relay := application.NewOutboxRelay(postgres.NewOutbox(pool), publisher, cfg.OutboxPollInterval, cfg.OutboxBatchSize, logger)
	metrics := observability.NewMetrics()
	consumer := rabbitmq.NewConsumer(cfg.RabbitMQURL, cfg.RabbitMQTimeout, application.NewAttachPolicy(quotes), logger, metrics)

	checks := map[string]httpapi.ReadinessCheck{"database": pool.Ping, "consumer": consumer.Ready}
	srv := newServer(":"+cfg.Port, newHandler(productCatalog, quotes, checks, docs, logger, metrics))

	ctx, stop := context.WithCancel(ctx)
	defer stop()

	var workers sync.WaitGroup
	workers.Go(func() { relay.Run(ctx) })
	workers.Go(func() { consumer.Run(ctx) })

	err = serve(ctx, srv, logger)
	stop()
	workers.Wait()
	return err
}

func newServer(addr string, handler http.Handler) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:       readTimeout,
		WriteTimeout:      writeTimeout,
		IdleTimeout:       idleTimeout,
	}
}

func openDocs(dir string) (fs.FS, error) {
	docs := os.DirFS(dir)
	if _, err := fs.Stat(docs, "openapi.yaml"); err != nil {
		return nil, fmt.Errorf("api docs: %w", err)
	}
	return docs, nil
}

func newDatabasePool(databaseURL string) (*pgxpool.Pool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), databasePingTimeout)
	defer cancel()

	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		return nil, fmt.Errorf("database: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("database: %w", err)
	}
	return pool, nil
}

func newRedisClient(cfg config.Config) (redis.UniversalClient, error) {
	client := redis.NewUniversalClient(&redis.UniversalOptions{
		Addrs:        []string{cfg.RedisAddr},
		DialTimeout:  cfg.RedisTimeout,
		ReadTimeout:  cfg.RedisTimeout,
		WriteTimeout: cfg.RedisTimeout,
	})
	if err := redisotel.InstrumentTracing(client); err != nil {
		_ = client.Close()
		return nil, fmt.Errorf("redis tracing: %w", err)
	}
	return client, nil
}

func newCatalog(cfg config.Config, redisClient redis.UniversalClient, logger *slog.Logger) application.Catalog {
	remote := catalog.NewClient(cfg.CatalogURL, &http.Client{
		Timeout:   cfg.CatalogTimeout,
		Transport: otelhttp.NewTransport(http.DefaultTransport),
	})
	shared := catalog.NewRedisCached(remote, redisClient, cfg.CatalogRedisCacheTTL, logger)
	return catalog.NewCached(shared, cfg.CatalogLocalCacheTTL)
}

func newHandler(productCatalog application.Catalog, repository application.QuoteRepository, checks map[string]httpapi.ReadinessCheck, docs fs.FS, logger *slog.Logger, metrics *observability.Metrics) http.Handler {
	createQuote := application.NewCreateQuote(productCatalog, repository)
	getQuote := application.NewGetQuote(repository)

	return httpapi.NewRouter(createQuote, getQuote, checks, docs, logger, metrics)
}

func serve(ctx context.Context, srv *http.Server, logger *slog.Logger) error {
	errCh := make(chan error, 1)
	go func() {
		logger.Log(ctx, observability.LevelNotice, "server listening", observability.MsgID("server.listening"), "addr", srv.Addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
	}

	logger.Log(ctx, observability.LevelNotice, "shutting down", observability.MsgID("server.shutting_down"))
	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}

func flushTraces(shutdown func(context.Context) error, logger *slog.Logger) {
	ctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := shutdown(ctx); err != nil {
		logger.WarnContext(ctx, "traces not flushed", observability.MsgID("tracing.flush_failed"), "error", err)
	}
}

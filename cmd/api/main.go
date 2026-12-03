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
	"syscall"
	"time"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/adapter/httpapi"
	"github.com/gabrielparanhosdev/insurance-quote-api/internal/adapter/memory"
	"github.com/gabrielparanhosdev/insurance-quote-api/internal/application"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))

	if err := run(logger); err != nil {
		logger.Error("server stopped with error", "error", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	port := envOrDefault("PORT", "8080")

	docs := os.DirFS(envOrDefault("API_DOCS_DIR", "api"))
	if _, err := fs.Stat(docs, "openapi.yaml"); err != nil {
		return fmt.Errorf("api docs: %w", err)
	}

	catalog := memory.SeedCatalog()
	repository := memory.NewQuoteRepository()
	publisher := memory.NewLogPublisher(logger)

	createQuote := application.NewCreateQuote(catalog, repository, publisher)
	getQuote := application.NewGetQuote(repository)

	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           httpapi.NewRouter(createQuote, getQuote, docs, logger),
		ReadHeaderTimeout: 5 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, 1)
	go func() {
		logger.Info("server listening", "addr", srv.Addr)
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

	logger.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}

func envOrDefault(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

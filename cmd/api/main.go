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
	"github.com/gabrielparanhosdev/insurance-quote-api/internal/config"
)

const (
	readHeaderTimeout = 5 * time.Second
	shutdownTimeout   = 10 * time.Second
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))

	if err := run(logger); err != nil {
		logger.Error("server stopped with error", "error", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	cfg := config.Load()

	docs, err := openDocs(cfg.DocsDir)
	if err != nil {
		return err
	}

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           newHandler(docs, logger),
		ReadHeaderTimeout: readHeaderTimeout,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	return serve(ctx, srv, logger)
}

func openDocs(dir string) (fs.FS, error) {
	docs := os.DirFS(dir)
	if _, err := fs.Stat(docs, "openapi.yaml"); err != nil {
		return nil, fmt.Errorf("api docs: %w", err)
	}
	return docs, nil
}

func newHandler(docs fs.FS, logger *slog.Logger) http.Handler {
	catalog := memory.SeedCatalog()
	repository := memory.NewQuoteRepository()
	publisher := memory.NewLogPublisher(logger)

	createQuote := application.NewCreateQuote(catalog, repository, publisher)
	getQuote := application.NewGetQuote(repository)

	return httpapi.NewRouter(createQuote, getQuote, docs, logger)
}

func serve(ctx context.Context, srv *http.Server, logger *slog.Logger) error {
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
	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}

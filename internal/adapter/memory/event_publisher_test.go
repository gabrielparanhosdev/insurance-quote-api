package memory_test

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/adapter/memory"
	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain/domaintest"
)

func TestLogPublisher(t *testing.T) {
	var buffer bytes.Buffer
	publisher := memory.NewLogPublisher(slog.New(slog.NewJSONHandler(&buffer, nil)))
	quote, _, _ := domaintest.ValidScenario()
	quote.ID = 7

	err := publisher.PublishQuoteReceived(context.Background(), quote)

	if err != nil {
		t.Fatalf("publish: %v", err)
	}
	if !strings.Contains(buffer.String(), `"event":"quote.received"`) || !strings.Contains(buffer.String(), `"quote_id":7`) {
		t.Fatalf("expected quote.received log with quote_id 7, got %s", buffer.String())
	}
}

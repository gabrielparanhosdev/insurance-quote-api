package application_test

import (
	"bytes"
	"context"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/application"
	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain"
)

const (
	relayInterval  = time.Second
	relayBatchSize = 2
)

func events(ids ...string) []domain.QuoteReceived {
	result := make([]domain.QuoteReceived, 0, len(ids))
	for _, id := range ids {
		result = append(result, domain.QuoteReceived{ID: id})
	}
	return result
}

func eventIDs(events []domain.QuoteReceived) []string {
	ids := make([]string, 0, len(events))
	for _, event := range events {
		ids = append(ids, event.ID)
	}
	return ids
}

type relayFixture struct {
	outbox    *fakeOutbox
	publisher *fakePublisher
	logs      *bytes.Buffer
	stop      context.CancelFunc
	stopped   chan struct{}
}

func startRelay(t *testing.T, outbox *fakeOutbox, publisher *fakePublisher) relayFixture {
	t.Helper()
	logs := &bytes.Buffer{}
	relay := application.NewOutboxRelay(outbox, publisher, relayInterval, relayBatchSize, slog.New(slog.NewTextHandler(logs, nil)))
	ctx, stop := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() {
		relay.Run(ctx)
		close(stopped)
	}()
	synctest.Wait()
	return relayFixture{outbox: outbox, publisher: publisher, logs: logs, stop: stop, stopped: stopped}
}

func (f relayFixture) shutdown(t *testing.T) {
	t.Helper()
	f.stop()
	synctest.Wait()
	select {
	case <-f.stopped:
	default:
		t.Fatal("expected the relay to stop after shutdown")
	}
}

func TestOutboxRelay(t *testing.T) {
	t.Run("relays pending events right away and then every interval", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			f := startRelay(t, &fakeOutbox{pending: events("a")}, &fakePublisher{})
			if got := eventIDs(f.publisher.published); !slices.Equal(got, []string{"a"}) {
				t.Fatalf("expected a relayed at startup, got %v", got)
			}

			f.outbox.pending = events("b")
			time.Sleep(relayInterval - time.Nanosecond)
			synctest.Wait()
			if got := eventIDs(f.publisher.published); !slices.Equal(got, []string{"a"}) {
				t.Fatalf("expected nothing before the interval, got %v", got)
			}
			time.Sleep(time.Nanosecond)
			synctest.Wait()

			if got := eventIDs(f.publisher.published); !slices.Equal(got, []string{"a", "b"}) {
				t.Fatalf("expected b relayed after the interval, got %v", got)
			}
			f.shutdown(t)
		})
	})

	t.Run("drains a backlog in full batches without waiting", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			f := startRelay(t, &fakeOutbox{pending: events("a", "b", "c", "d", "e")}, &fakePublisher{})

			if got := eventIDs(f.publisher.published); !slices.Equal(got, []string{"a", "b", "c", "d", "e"}) {
				t.Fatalf("expected the whole backlog relayed at once, got %v", got)
			}
			if !slices.Equal(f.outbox.limits, []int{relayBatchSize, relayBatchSize, relayBatchSize}) {
				t.Fatalf("expected three batches of %d, got %v", relayBatchSize, f.outbox.limits)
			}
			f.shutdown(t)
		})
	})

	t.Run("a failed relay is logged and retried on the next interval", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			f := startRelay(t, &fakeOutbox{pending: events("a", "b", "c")}, &fakePublisher{err: errInfra})
			if len(f.outbox.limits) != 1 || len(f.publisher.published) != 0 {
				t.Fatalf("expected one failed attempt, got %d attempts and %v", len(f.outbox.limits), f.publisher.published)
			}
			if logs := f.logs.String(); !strings.Contains(logs, "relay outbox failed") || !strings.Contains(logs, "outbox.relay_failed") || !strings.Contains(logs, errInfra.Error()) {
				t.Fatalf("expected the failure to be logged, got %q", logs)
			}

			f.publisher.err = nil
			time.Sleep(relayInterval)
			synctest.Wait()

			if got := eventIDs(f.publisher.published); !slices.Equal(got, []string{"a", "b", "c"}) {
				t.Fatalf("expected the events relayed on retry, got %v", got)
			}
			f.shutdown(t)
		})
	})

	t.Run("stops on shutdown without logging the interruption", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			f := startRelay(t, &fakeOutbox{pending: events("a")}, &fakePublisher{block: true})

			f.shutdown(t)

			if logs := f.logs.String(); logs != "" {
				t.Fatalf("expected no log on shutdown, got %q", logs)
			}
		})
	})
}

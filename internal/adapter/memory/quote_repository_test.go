package memory_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/adapter/memory"
	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain"
	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain/domaintest"
)

func TestQuoteRepository(t *testing.T) {
	ctx := context.Background()

	t.Run("save assigns sequential ids and timestamps", func(t *testing.T) {
		repository := memory.NewQuoteRepository()
		quote, _, _ := domaintest.ValidScenario()

		first, err := repository.Save(ctx, quote)
		if err != nil {
			t.Fatalf("save: %v", err)
		}
		second, _ := repository.Save(ctx, quote)

		if first.ID != 1 || second.ID != 2 {
			t.Fatalf("expected ids 1 and 2, got %d and %d", first.ID, second.ID)
		}
		if first.CreatedAt.IsZero() || !first.UpdatedAt.Equal(first.CreatedAt) {
			t.Fatalf("expected created_at set and equal to updated_at, got %v %v", first.CreatedAt, first.UpdatedAt)
		}
	})

	t.Run("find returns saved quote", func(t *testing.T) {
		repository := memory.NewQuoteRepository()
		quote, _, _ := domaintest.ValidScenario()
		saved, _ := repository.Save(ctx, quote)

		found, err := repository.FindByID(ctx, saved.ID)

		if err != nil {
			t.Fatalf("find: %v", err)
		}
		if found.ID != saved.ID || found.ProductID != quote.ProductID {
			t.Fatalf("unexpected quote: %+v", found)
		}
	})

	t.Run("find unknown id", func(t *testing.T) {
		repository := memory.NewQuoteRepository()

		_, err := repository.FindByID(ctx, 99)

		if !errors.Is(err, domain.ErrQuoteNotFound) {
			t.Fatalf("expected ErrQuoteNotFound, got %v", err)
		}
	})

	t.Run("concurrent saves get unique ids", func(t *testing.T) {
		repository := memory.NewQuoteRepository()
		quote, _, _ := domaintest.ValidScenario()
		const total = 50
		ids := make(chan int64, total)
		var wg sync.WaitGroup

		for range total {
			wg.Add(1)
			go func() {
				defer wg.Done()
				saved, _ := repository.Save(ctx, quote)
				ids <- saved.ID
			}()
		}
		wg.Wait()
		close(ids)

		seen := map[int64]bool{}
		for id := range ids {
			if seen[id] {
				t.Fatalf("duplicate id %d", id)
			}
			seen[id] = true
		}
		if len(seen) != total {
			t.Fatalf("expected %d unique ids, got %d", total, len(seen))
		}
	})
}

package application_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/application"
	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain"
	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain/domaintest"
)

type fixture struct {
	quote      domain.Quote
	catalog    *fakeCatalog
	repository *fakeRepository
	publisher  *fakePublisher
}

func newFixture() fixture {
	quote, product, offer := domaintest.ValidScenario()
	return fixture{
		quote:      quote,
		catalog:    &fakeCatalog{product: product, offer: offer},
		repository: &fakeRepository{},
		publisher:  &fakePublisher{},
	}
}

func (f fixture) execute() (domain.Quote, error) {
	useCase := application.NewCreateQuote(f.catalog, f.repository, f.publisher)
	return useCase.Execute(context.Background(), f.quote)
}

func TestCreateQuote(t *testing.T) {
	f := newFixture()

	created, err := f.execute()

	if err != nil {
		t.Fatalf("expected nil, got %v", err)
	}
	if created.ID != 1 {
		t.Fatalf("expected ID 1, got %d", created.ID)
	}
	if len(f.repository.saved) != 1 {
		t.Fatalf("expected 1 saved quote, got %d", len(f.repository.saved))
	}
	if len(f.publisher.published) != 1 || f.publisher.published[0].ID != created.ID {
		t.Fatalf("expected published quote with ID %d, got %v", created.ID, f.publisher.published)
	}
}

func TestCreateQuoteFailures(t *testing.T) {
	t.Run("catalog fails on product", func(t *testing.T) {
		f := newFixture()
		f.catalog.productErr = errInfra

		_, err := f.execute()

		if !errors.Is(err, errInfra) {
			t.Fatalf("expected infra error, got %v", err)
		}
		assertNothingSaved(t, f)
		assertNothingPublished(t, f)
	})

	t.Run("catalog fails on offer", func(t *testing.T) {
		f := newFixture()
		f.catalog.offerErr = errInfra

		_, err := f.execute()

		if !errors.Is(err, errInfra) {
			t.Fatalf("expected infra error, got %v", err)
		}
		assertNothingSaved(t, f)
		assertNothingPublished(t, f)
	})

	t.Run("product not found", func(t *testing.T) {
		f := newFixture()
		f.catalog.productErr = fmt.Errorf("product %s: %w", f.quote.ProductID, domain.ErrProductNotFound)

		_, err := f.execute()

		assertViolations(t, err, []domain.Violation{
			{Field: domain.FieldProductID, Message: domain.MsgProductNotFound, Value: f.quote.ProductID},
		})
		assertNothingSaved(t, f)
		assertNothingPublished(t, f)
	})

	t.Run("offer not found", func(t *testing.T) {
		f := newFixture()
		f.catalog.offerErr = fmt.Errorf("offer %s: %w", f.quote.OfferID, domain.ErrOfferNotFound)

		_, err := f.execute()

		assertViolations(t, err, []domain.Violation{
			{Field: domain.FieldOfferID, Message: domain.MsgOfferNotFound, Value: f.quote.OfferID},
		})
		assertNothingSaved(t, f)
		assertNothingPublished(t, f)
	})

	t.Run("invalid quote", func(t *testing.T) {
		f := newFixture()
		f.catalog.product.Active = false

		_, err := f.execute()

		var vErr *domain.ValidationError
		if !errors.As(err, &vErr) {
			t.Fatalf("expected ValidationError, got %v", err)
		}
		assertNothingSaved(t, f)
		assertNothingPublished(t, f)
	})

	t.Run("repository fails", func(t *testing.T) {
		f := newFixture()
		f.repository.err = errInfra

		_, err := f.execute()

		if !errors.Is(err, errInfra) {
			t.Fatalf("expected infra error, got %v", err)
		}
		assertNothingPublished(t, f)
	})

	t.Run("publisher fails", func(t *testing.T) {
		f := newFixture()
		f.publisher.err = errInfra

		_, err := f.execute()

		if !errors.Is(err, errInfra) {
			t.Fatalf("expected infra error, got %v", err)
		}
		if len(f.repository.saved) != 1 {
			t.Fatalf("expected quote saved before publish, got %d", len(f.repository.saved))
		}
	})
}

func assertViolations(t *testing.T, err error, want []domain.Violation) {
	t.Helper()
	var vErr *domain.ValidationError
	if !errors.As(err, &vErr) {
		t.Fatalf("expected ValidationError, got %v", err)
	}
	if !slices.Equal(vErr.Violations, want) {
		t.Fatalf("expected %v, got %v", want, vErr.Violations)
	}
}

func assertNothingSaved(t *testing.T, f fixture) {
	t.Helper()
	if len(f.repository.saved) != 0 {
		t.Fatalf("expected nothing saved, got %v", f.repository.saved)
	}
}

func assertNothingPublished(t *testing.T, f fixture) {
	t.Helper()
	if len(f.publisher.published) != 0 {
		t.Fatalf("expected nothing published, got %v", f.publisher.published)
	}
}

package application_test

import (
	"context"
	"errors"
	"testing"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/application"
	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain"
	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain/domaintest"
)

func TestGetQuote(t *testing.T) {
	t.Run("quote found", func(t *testing.T) {
		quote, _, _ := domaintest.ValidScenario()
		repository := &fakeRepository{}
		saved, _ := repository.Save(context.Background(), quote)
		useCase := application.NewGetQuote(repository)

		found, err := useCase.Execute(context.Background(), saved.ID)

		if err != nil {
			t.Fatalf("expected nil, got %v", err)
		}
		if found.ID != saved.ID || found.ProductID != saved.ProductID {
			t.Fatalf("expected quote %d, got %v", saved.ID, found)
		}
	})

	t.Run("quote not found", func(t *testing.T) {
		useCase := application.NewGetQuote(&fakeRepository{})

		_, err := useCase.Execute(context.Background(), 42)

		if !errors.Is(err, domain.ErrQuoteNotFound) {
			t.Fatalf("expected ErrQuoteNotFound, got %v", err)
		}
	})

	t.Run("repository fails", func(t *testing.T) {
		useCase := application.NewGetQuote(&fakeRepository{err: errInfra})

		_, err := useCase.Execute(context.Background(), 1)

		if !errors.Is(err, errInfra) {
			t.Fatalf("expected infra error, got %v", err)
		}
	})
}

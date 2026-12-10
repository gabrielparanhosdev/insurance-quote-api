package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain"
)

const (
	quoteReceived = "insurance-quote-received"

	insertQuote = `
		WITH inserted AS (
			INSERT INTO quotes (
				product_id, offer_id, category,
				total_monthly_premium_amount_cents, total_coverage_amount_cents,
				coverages, assistances, customer
			)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
			RETURNING *
		), recorded AS (
			INSERT INTO outbox (event_type, aggregate_id, payload, trace_context)
			SELECT $9, id, to_jsonb(inserted), $10 FROM inserted
		)
		SELECT id, created_at, updated_at FROM inserted`

	quoteColumns = `
		q.id, q.insurance_policy_id, q.product_id, q.offer_id, q.category,
		q.total_monthly_premium_amount_cents, q.total_coverage_amount_cents,
		q.coverages, q.assistances, q.customer, q.created_at, q.updated_at`

	selectQuote = `SELECT ` + quoteColumns + ` FROM quotes q WHERE q.id = $1`

	attachPolicy = `
		UPDATE quotes
		SET insurance_policy_id = coalesce(insurance_policy_id, $2),
			updated_at = CASE WHEN insurance_policy_id IS NULL THEN now() ELSE updated_at END
		WHERE id = $1
		RETURNING insurance_policy_id`
)

type QuoteRepository struct {
	pool *pgxpool.Pool
}

func NewQuoteRepository(pool *pgxpool.Pool) *QuoteRepository {
	return &QuoteRepository{pool: pool}
}

func (r *QuoteRepository) Save(ctx context.Context, quote domain.Quote) (domain.Quote, error) {
	traceContext := propagation.MapCarrier{}
	otel.GetTextMapPropagator().Inject(ctx, traceContext)
	err := r.pool.QueryRow(ctx, insertQuote,
		quote.ProductID,
		quote.OfferID,
		quote.Category,
		quote.TotalMonthlyPremiumAmount,
		quote.TotalCoverageAmount,
		quote.Coverages,
		quote.Assistances,
		customerRecord(quote.Customer),
		quoteReceived,
		traceContext,
	).Scan(&quote.ID, &quote.CreatedAt, &quote.UpdatedAt)
	if err != nil {
		return domain.Quote{}, fmt.Errorf("insert quote: %w", err)
	}
	quote.CreatedAt = quote.CreatedAt.UTC()
	quote.UpdatedAt = quote.UpdatedAt.UTC()
	return quote, nil
}

func (r *QuoteRepository) FindByID(ctx context.Context, id int64) (domain.Quote, error) {
	quote, err := scanQuote(r.pool.QueryRow(ctx, selectQuote, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Quote{}, domain.ErrQuoteNotFound
	}
	if err != nil {
		return domain.Quote{}, fmt.Errorf("select quote %d: %w", id, err)
	}
	return quote, nil
}

func (r *QuoteRepository) AttachPolicy(ctx context.Context, quoteID, policyID int64) error {
	var attached int64
	err := r.pool.QueryRow(ctx, attachPolicy, quoteID, policyID).Scan(&attached)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrQuoteNotFound
	}
	if err != nil {
		return fmt.Errorf("update quote %d: %w", quoteID, err)
	}
	if attached != policyID {
		return domain.ErrPolicyAlreadyAttached
	}
	return nil
}

func scanQuote(row pgx.Row, leading ...any) (domain.Quote, error) {
	var quote domain.Quote
	var customer customerRecord
	err := row.Scan(append(leading,
		&quote.ID,
		&quote.InsurancePolicyID,
		&quote.ProductID,
		&quote.OfferID,
		&quote.Category,
		&quote.TotalMonthlyPremiumAmount,
		&quote.TotalCoverageAmount,
		&quote.Coverages,
		&quote.Assistances,
		&customer,
		&quote.CreatedAt,
		&quote.UpdatedAt,
	)...)
	if err != nil {
		return domain.Quote{}, err
	}
	quote.Customer = domain.Customer(customer)
	quote.CreatedAt = quote.CreatedAt.UTC()
	quote.UpdatedAt = quote.UpdatedAt.UTC()
	return quote, nil
}

type customerRecord struct {
	DocumentNumber string `json:"document_number"`
	Name           string `json:"name"`
	Type           string `json:"type"`
	Gender         string `json:"gender"`
	DateOfBirth    string `json:"date_of_birth"`
	Email          string `json:"email"`
	PhoneNumber    int64  `json:"phone_number"`
}

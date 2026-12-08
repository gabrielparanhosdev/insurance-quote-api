CREATE TABLE quotes (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    insurance_policy_id BIGINT,
    product_id TEXT NOT NULL,
    offer_id TEXT NOT NULL,
    category TEXT NOT NULL,
    total_monthly_premium_amount_cents BIGINT NOT NULL,
    total_coverage_amount_cents BIGINT NOT NULL,
    coverages JSONB NOT NULL,
    assistances TEXT[] NOT NULL,
    customer JSONB NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

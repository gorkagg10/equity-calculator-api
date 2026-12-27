CREATE TABLE transaction_batches (
    id uuid PRIMARY KEY,
    portfolio_id uuid NOT NULL REFERENCES portfolios(id),
    idempotency_key uuid NOT NULL,
    request_payload jsonb NOT NULL,
    created_at timestamp NOT NULL,
    updated_at timestamp NOT NULL,
    CONSTRAINT transaction_batches_portfolio_idempotency_key UNIQUE (portfolio_id, idempotency_key)
);

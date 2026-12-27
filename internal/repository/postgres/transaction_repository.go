package postgres

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"

	"github.com/gorkagg10/equity-calculator-api/internal/domain"
	"github.com/gorkagg10/equity-calculator-api/internal/service"
)

type TransactionRepository struct {
	pgClient *sql.DB
}

func NewTransactionRepository(pgClient *sql.DB) *TransactionRepository {
	return &TransactionRepository{
		pgClient: pgClient,
	}
}

func (t TransactionRepository) Add(ctx context.Context, domainTransaction *domain.Transaction) error {
	transaction := NewTransaction(
		domainTransaction.ID(),
		domainTransaction.PortfolioID(),
		domainTransaction.AssetID(),
		domainTransaction.Type(),
		domainTransaction.Quantity(),
		domainTransaction.UnitPrice(),
		domainTransaction.Currency(),
		domainTransaction.CreatedAt(),
		domainTransaction.UpdatedAt(),
	)

	if err := t.pgClient.QueryRowContext(
		ctx,
		`INSERT INTO transactions (id, portfolio_id, asset_id, transaction_type, quantity, unit_price, currency, created_at, updated_at)
				VALUES($1, $2, $3, $4, $5, $6, $7, $8, $9);`,
		transaction.ID,
		transaction.PortfolioID,
		transaction.AssetID,
		transaction.TransactionType,
		transaction.Quantity,
		transaction.UnitPrice,
		transaction.Currency,
		transaction.CreatedAt,
		transaction.UpdatedAt,
	).Err(); err != nil {
		slog.ErrorContext(ctx, "inserting transaction in database", slog.String("error", err.Error()))
		return err
	}
	return nil
}

func insertRegistrationTransactions(
	ctx context.Context, db dbExecutor, portfolioID, batchID uuid.UUID, at time.Time, executions []service.RegistrationExecution,
) error {
	if len(executions) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, len(executions))
	assets := make([]uuid.UUID, len(executions))
	types := make([]string, len(executions))
	quantities := make([]string, len(executions))
	prices := make([]string, len(executions))
	currencies := make([]string, len(executions))
	for i, execution := range executions {
		ids[i], assets[i], types[i] = execution.ID, execution.AssetID, execution.Type
		quantities[i], prices[i], currencies[i] = execution.Quantity.String(), execution.UnitPrice.String(), execution.Currency
	}
	result, err := db.ExecContext(ctx, `
		INSERT INTO transactions
			(id, portfolio_id, asset_id, transaction_type, quantity, unit_price, currency,
			 created_at, updated_at, batch_id, batch_index)
		SELECT e.id, $1, e.asset_id, e.transaction_type, e.quantity, e.unit_price, e.currency,
		       $3, $3, $2, CASE WHEN $2::uuid IS NOT NULL THEN (e.ordinal - 1)::smallint END
		FROM unnest($4::uuid[], $5::uuid[], $6::text[], $7::numeric[], $8::numeric[], $9::text[])
			WITH ORDINALITY AS e(id, asset_id, transaction_type, quantity, unit_price, currency, ordinal)
		WHERE $2::uuid IS NULL OR EXISTS (
			SELECT 1 FROM transaction_batches WHERE id = $2 AND portfolio_id = $1
		)`,
		portfolioID, uuid.NullUUID{UUID: batchID, Valid: batchID != uuid.Nil}, at,
		pq.Array(ids), pq.Array(assets), pq.Array(types), pq.Array(quantities), pq.Array(prices), pq.Array(currencies))
	if err != nil {
		return fmt.Errorf("inserting registration transactions: %w", err)
	}
	inserted, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("counting inserted registration transactions: %w", err)
	}
	if inserted != int64(len(executions)) {
		return fmt.Errorf("batch %s does not belong to locked portfolio %s", batchID, portfolioID)
	}
	return nil
}

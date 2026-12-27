package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/gorkagg10/equity-calculator-api/internal/service"
)

func (r transactionRegistration) FindBatchByKey(ctx context.Context, key uuid.UUID) (*service.StoredTransactionBatch, error) {
	batch := service.StoredTransactionBatch{IdempotencyKey: key}
	err := r.db.QueryRowContext(ctx, `
		SELECT id, request_payload::text, created_at
		FROM transaction_batches
		WHERE portfolio_id = $1 AND idempotency_key = $2`, r.portfolioID, key).
		Scan(&batch.ID, (*[]byte)(&batch.RequestPayload), &batch.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("finding transaction batch by key: %w", err)
	}
	return &batch, nil
}

func (r transactionRegistration) CreateBatch(ctx context.Context, batch service.StoredTransactionBatch) error {
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO transaction_batches
			(id, portfolio_id, idempotency_key, request_payload, created_at, updated_at)
		VALUES ($1, $2, $3, $4::jsonb, $5, $5)`,
		batch.ID, r.portfolioID, batch.IdempotencyKey, string(batch.RequestPayload), batch.CreatedAt)
	if err != nil {
		return fmt.Errorf("creating transaction batch: %w", err)
	}
	return nil
}

func (r transactionRegistration) LoadBatchResult(ctx context.Context, batchID uuid.UUID) (*service.TransactionBatchResult, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT t.id, t.asset_id
		FROM transaction_batches b
		LEFT JOIN transactions t ON t.batch_id = b.id AND t.portfolio_id = b.portfolio_id
		WHERE b.portfolio_id = $1 AND b.id = $2
		ORDER BY t.batch_index`, r.portfolioID, batchID)
	if err != nil {
		return nil, fmt.Errorf("loading transaction batch result: %w", err)
	}
	defer rows.Close()

	var result *service.TransactionBatchResult
	for rows.Next() {
		var id, assetID uuid.NullUUID
		if err := rows.Scan(&id, &assetID); err != nil {
			return nil, fmt.Errorf("scanning transaction batch result: %w", err)
		}
		if !id.Valid || !assetID.Valid {
			return nil, fmt.Errorf("transaction batch %s has missing execution data", batchID)
		}
		if result == nil {
			result = &service.TransactionBatchResult{BatchID: batchID}
		}
		result.Transactions = append(result.Transactions, service.RegisteredTransaction{ID: id.UUID, AssetID: assetID.UUID})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading transaction batch result: %w", err)
	}
	return result, nil
}

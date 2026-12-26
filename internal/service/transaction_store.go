package service

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"github.com/gorkagg10/equity-calculator-api/internal/domain"
)

// TransactionStore runs a registration under an exclusive writer lock for one
// portfolio. A nil callback error commits; any callback error rolls back.
type TransactionStore interface {
	WithinTransaction(ctx context.Context, portfolioID uuid.UUID, register func(TransactionRegistration) error) error
}

// TransactionRegistration is scoped to the locked portfolio and is valid only
// for the duration of the callback. Its methods must be called sequentially.
type TransactionRegistration interface {
	// FindBatchByKey returns nil without error when no batch exists.
	FindBatchByKey(ctx context.Context, key uuid.UUID) (*StoredTransactionBatch, error)
	FindAssets(ctx context.Context, assetIDs []uuid.UUID) (map[uuid.UUID]struct{}, error)
	LoadPositions(ctx context.Context, assetIDs []uuid.UUID) (map[uuid.UUID]domain.Quantity, error)
	CreateBatch(ctx context.Context, batch StoredTransactionBatch) error
	// InsertTransactions assigns batch indexes in slice order. A nil UUID
	// writes transactions without batch metadata.
	InsertTransactions(ctx context.Context, batchID uuid.UUID, at time.Time, executions []RegistrationExecution) error
	UpsertPositions(ctx context.Context, at time.Time, positions []RegistrationPosition) error
	// LoadBatchResult returns nil without error for a missing batch.
	LoadBatchResult(ctx context.Context, batchID uuid.UUID) (*TransactionBatchResult, error)
}

type StoredTransactionBatch struct {
	ID             uuid.UUID
	IdempotencyKey uuid.UUID
	RequestPayload json.RawMessage
	CreatedAt      time.Time
}

type RegistrationExecution struct {
	ID uuid.UUID
	domain.TransactionBatchItem
}

type RegistrationPosition struct {
	ID       uuid.UUID
	AssetID  uuid.UUID
	Quantity domain.Quantity
	Currency string
}

type TransactionBatchResult struct {
	BatchID      uuid.UUID
	Transactions []RegisteredTransaction
}

type RegisteredTransaction struct {
	ID      uuid.UUID
	AssetID uuid.UUID
}

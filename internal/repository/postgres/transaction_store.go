package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"

	"github.com/gorkagg10/equity-calculator-api/internal/domain"
	"github.com/gorkagg10/equity-calculator-api/internal/service"
)

type TransactionStore struct {
	db *sql.DB
}

var _ service.TransactionStore = (*TransactionStore)(nil)

func NewTransactionStore(db *sql.DB) *TransactionStore {
	return &TransactionStore{db: db}
}

func (s *TransactionStore) WithinTransaction(
	ctx context.Context,
	portfolioID uuid.UUID,
	register func(service.TransactionRegistration) error,
) (err error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return fmt.Errorf("beginning transaction registration: %w", err)
	}
	defer func() {
		if rollbackErr := tx.Rollback(); rollbackErr != nil && !errors.Is(rollbackErr, sql.ErrTxDone) {
			err = errors.Join(err, fmt.Errorf("rolling back transaction registration: %w", rollbackErr))
		}
	}()

	if err := lockPortfolio(ctx, tx, portfolioID); err != nil {
		return err
	}
	registration := transactionRegistration{db: tx, portfolioID: portfolioID}
	if err := register(registration); err != nil {
		return fmt.Errorf("registering transactions: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("committing transaction registration: %w", err)
	}
	return nil
}

type transactionRegistration struct {
	db          dbExecutor
	portfolioID uuid.UUID
}

func (r transactionRegistration) FindAssets(ctx context.Context, assetIDs []uuid.UUID) (map[uuid.UUID]struct{}, error) {
	assets := make(map[uuid.UUID]struct{}, len(assetIDs))
	if len(assetIDs) == 0 {
		return assets, nil
	}
	rows, err := r.db.QueryContext(ctx, `SELECT id FROM assets WHERE id = ANY($1::uuid[])`, pq.Array(assetIDs))
	if err != nil {
		return nil, fmt.Errorf("finding registration assets: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scanning registration asset: %w", err)
		}
		assets[id] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading registration assets: %w", err)
	}
	return assets, nil
}

func (r transactionRegistration) LoadPositions(ctx context.Context, assetIDs []uuid.UUID) (map[uuid.UUID]domain.Quantity, error) {
	return loadRegistrationPositions(ctx, r.db, r.portfolioID, assetIDs)
}

func (r transactionRegistration) InsertTransactions(ctx context.Context, batchID uuid.UUID, at time.Time, executions []service.RegistrationExecution) error {
	return insertRegistrationTransactions(ctx, r.db, r.portfolioID, batchID, at, executions)
}

func (r transactionRegistration) UpsertPositions(ctx context.Context, at time.Time, positions []service.RegistrationPosition) error {
	return upsertRegistrationPositions(ctx, r.db, r.portfolioID, at, positions)
}

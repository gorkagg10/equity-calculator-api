package postgres_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/require"

	"github.com/gorkagg10/equity-calculator-api/internal/domain"
	"github.com/gorkagg10/equity-calculator-api/internal/repository/postgres"
	"github.com/gorkagg10/equity-calculator-api/internal/service"
)

func TestTransactionStoreRollback(t *testing.T) {
	db := startDatabase(t)
	require.NoError(t, postgres.Migrate(db, "app-test", "migrations"))
	portfolio, asset := seedBatchMigrationData(t, db)
	portfolioID, assetID := uuid.MustParse(portfolio), uuid.MustParse(asset)
	store := postgres.NewTransactionStore(db)
	callbackErr := errors.New("stop registration")
	tests := []struct {
		name       string
		failUpsert bool
	}{
		{name: "callback failure after successful writes"},
		{name: "position upsert failure after transaction insert", failUpsert: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := t.Context()
			at := time.Now().UTC()
			execution := storeTestExecution(t, assetID, "1")
			batch := service.StoredTransactionBatch{
				ID: uuid.New(), IdempotencyKey: uuid.New(), RequestPayload: []byte(`{"transactions":[]}`), CreatedAt: at,
			}
			err := store.WithinTransaction(ctx, portfolioID, func(r service.TransactionRegistration) error {
				require.NoError(t, r.CreateBatch(ctx, batch))
				require.NoError(t, r.InsertTransactions(ctx, batch.ID, at, []service.RegistrationExecution{execution}))
				position := service.RegistrationPosition{ID: uuid.New(), AssetID: assetID, Quantity: execution.Quantity, Currency: "EUR"}
				if tt.failUpsert {
					position.AssetID = uuid.New()
				}
				if err := r.UpsertPositions(ctx, at, []service.RegistrationPosition{position}); err != nil {
					return err
				}
				return callbackErr
			})
			if tt.failUpsert {
				var pgErr *pgconn.PgError
				require.ErrorAs(t, err, &pgErr)
				require.Equal(t, "23503", pgErr.Code)
			} else {
				require.ErrorIs(t, err, callbackErr)
			}
			var batches, transactions, positions int
			require.NoError(t, db.QueryRowContext(ctx, `
				SELECT (SELECT count(*) FROM transaction_batches WHERE portfolio_id = $1),
				       (SELECT count(*) FROM transactions WHERE portfolio_id = $1),
				       (SELECT count(*) FROM positions WHERE portfolio_id = $1)`, portfolioID).
				Scan(&batches, &transactions, &positions))
			require.Zero(t, batches)
			require.Zero(t, transactions)
			require.Zero(t, positions)
		})
	}

	err := store.WithinTransaction(t.Context(), uuid.New(), func(service.TransactionRegistration) error {
		t.Fatal("callback must not run for a missing portfolio")
		return nil
	})
	require.ErrorIs(t, err, domain.ErrPortfolioNotFound)
}

func TestTransactionStorePortfolioLock(t *testing.T) {
	// Use the production driver because drivers report query cancellation differently.
	db := startDatabaseWithDriver(t, "postgres")
	require.NoError(t, postgres.Migrate(db, "app-test", "migrations"))
	portfolio, asset := seedBatchMigrationData(t, db)
	portfolioID, assetID := uuid.MustParse(portfolio), uuid.MustParse(asset)
	otherPortfolioID := addStoreTestPortfolio(t, db)
	store := postgres.NewTransactionStore(db)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	execution := storeTestExecution(t, assetID, "0.00000001")

	locked := make(chan struct{})
	release := make(chan struct{})
	firstDone := make(chan error, 1)
	go func() {
		firstDone <- store.WithinTransaction(ctx, portfolioID, func(r service.TransactionRegistration) error {
			close(locked)
			select {
			case <-release:
				return addStoreTestExecution(ctx, r, execution)
			case <-ctx.Done():
				return ctx.Err()
			}
		})
	}()
	select {
	case <-locked:
	case err := <-firstDone:
		t.Fatalf("first registration did not acquire the lock: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}

	waitForBlockedRegistration := func() {
		t.Helper()
		require.Eventually(t, func() bool {
			var waiting bool
			err := db.QueryRowContext(ctx, `
				SELECT EXISTS (SELECT 1 FROM pg_stat_activity
					WHERE datname = current_database() AND wait_event_type = 'Lock'
						AND query LIKE '%FOR NO KEY UPDATE%')`).Scan(&waiting)
			return err == nil && waiting
		}, 3*time.Second, 20*time.Millisecond)
	}

	waitCtx, cancelWait := context.WithCancel(ctx)
	defer cancelWait()
	canceledDone := make(chan error, 1)
	go func() {
		canceledDone <- store.WithinTransaction(waitCtx, portfolioID, func(service.TransactionRegistration) error {
			return errors.New("canceled registration unexpectedly acquired the lock")
		})
	}()
	waitForBlockedRegistration()
	cancelWait()
	select {
	case err := <-canceledDone:
		require.ErrorIs(t, err, context.Canceled)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}

	otherCtx, cancelOther := context.WithTimeout(ctx, 3*time.Second)
	defer cancelOther()
	require.NoError(t, store.WithinTransaction(otherCtx, otherPortfolioID, func(service.TransactionRegistration) error {
		return nil
	}))

	secondExecution := execution
	secondExecution.ID = uuid.New()
	secondDone := make(chan error, 1)
	go func() {
		secondDone <- store.WithinTransaction(ctx, portfolioID, func(r service.TransactionRegistration) error {
			return addStoreTestExecution(ctx, r, secondExecution)
		})
	}()
	waitForBlockedRegistration()
	close(release)
	require.NoError(t, <-firstDone)
	require.NoError(t, <-secondDone)

	require.NoError(t, store.WithinTransaction(ctx, portfolioID, func(r service.TransactionRegistration) error {
		balances, err := r.LoadPositions(ctx, []uuid.UUID{assetID})
		require.NoError(t, err)
		require.Equal(t, "0.00000002", balances[assetID].String())
		return nil
	}))
}

func addStoreTestExecution(ctx context.Context, r service.TransactionRegistration, execution service.RegistrationExecution) error {
	balances, err := r.LoadPositions(ctx, []uuid.UUID{execution.AssetID})
	if err != nil {
		return err
	}
	quantity, err := balances[execution.AssetID].Add(execution.Quantity)
	if err != nil {
		return err
	}
	at := time.Now().UTC()
	if err := r.InsertTransactions(ctx, uuid.Nil, at, []service.RegistrationExecution{execution}); err != nil {
		return err
	}
	return r.UpsertPositions(ctx, at, []service.RegistrationPosition{
		{ID: uuid.New(), AssetID: execution.AssetID, Quantity: quantity, Currency: execution.Currency},
	})
}

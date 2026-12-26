package postgres_test

import (
	"database/sql"
	"testing"

	"github.com/golang-migrate/migrate/v4"
	migratepostgres "github.com/golang-migrate/migrate/v4/database/postgres"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/require"

	"github.com/gorkagg10/equity-calculator-api/internal/repository/postgres"
)

func TestTransactionBatchMigrationsFreshInstall(t *testing.T) {
	db := startDatabase(t)
	ctx := t.Context()
	require.NoError(t, postgres.Migrate(db, "app-test", "migrations"))
	portfolioID, assetID := seedBatchMigrationData(t, db)
	otherPortfolioID := uuid.NewString()
	_, err := db.ExecContext(ctx, `
		INSERT INTO portfolios (id, name, created_at, updated_at)
		VALUES ($1, 'other', now(), now())`, otherPortfolioID)
	require.NoError(t, err)

	const insertBatch = `
		INSERT INTO transaction_batches
			(id, portfolio_id, idempotency_key, request_payload, created_at, updated_at)
		VALUES ($1, $2, $3, '{"transactions": []}', now(), now())`
	batchID, key := uuid.NewString(), uuid.NewString()
	_, err = db.ExecContext(ctx, insertBatch, batchID, portfolioID, key)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, insertBatch, uuid.NewString(), otherPortfolioID, key)
	require.NoError(t, err)

	_, err = db.ExecContext(ctx, insertBatch, uuid.NewString(), portfolioID, key)
	requireBatchMigrationConstraint(t, err, "23505", "transaction_batches_portfolio_idempotency_key")
	_, err = db.ExecContext(ctx, insertBatch, uuid.NewString(), uuid.NewString(), key)
	requireBatchMigrationConstraint(t, err, "23503", "transaction_batches_portfolio_id_fkey")

	const insertTransaction = `
		INSERT INTO transactions
			(id, portfolio_id, asset_id, transaction_type, quantity, unit_price, currency,
			 created_at, updated_at, batch_id, batch_index)
		VALUES ($1, $2, $3, 'BUY', 1, 2, 'EUR', now(), now(), $4, $5)`
	for _, index := range []int{99, 0} {
		_, err = db.ExecContext(ctx, insertTransaction,
			uuid.NewString(), portfolioID, assetID, batchID, index)
		require.NoError(t, err)
	}

	tests := []struct {
		name       string
		batchID    any
		index      any
		code       string
		constraint string
	}{
		{"duplicate index", batchID, 0, "23505", "transactions_batch_index_unique"},
		{"missing index", batchID, nil, "23514", "transactions_batch_fields_paired"},
		{"missing batch", nil, 1, "23514", "transactions_batch_fields_paired"},
		{"negative index", batchID, -1, "23514", "transactions_batch_index_range"},
		{"index above limit", batchID, 100, "23514", "transactions_batch_index_range"},
		{"unknown batch", uuid.NewString(), 1, "23503", "transactions_batch_id_fkey"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := db.ExecContext(t.Context(), insertTransaction,
				uuid.NewString(), portfolioID, assetID, tt.batchID, tt.index)
			requireBatchMigrationConstraint(t, err, tt.code, tt.constraint)
		})
	}
}

func TestTransactionBatchMigrationsUpgradeAndRollback(t *testing.T) {
	db := startDatabase(t)
	ctx := t.Context()
	driver, err := migratepostgres.WithInstance(db, &migratepostgres.Config{})
	require.NoError(t, err)
	migrator, err := migrate.NewWithDatabaseInstance("file://migrations", "app-test", driver)
	require.NoError(t, err)
	t.Cleanup(func() {
		sourceErr, databaseErr := migrator.Close()
		require.NoError(t, sourceErr)
		require.NoError(t, databaseErr)
	})
	require.NoError(t, migrator.Migrate(5))
	portfolioID, assetID := seedBatchMigrationData(t, db)
	beforeUpgrade := uuid.NewString()
	insertLegacyTransaction(t, db, beforeUpgrade, portfolioID, assetID)

	require.NoError(t, migrator.Migrate(7))
	afterUpgrade := uuid.NewString()
	insertLegacyTransaction(t, db, afterUpgrade, portfolioID, assetID)
	var count int
	err = db.QueryRowContext(ctx, `
		SELECT count(*) FROM transactions
		WHERE id IN ($1, $2) AND batch_id IS NULL AND batch_index IS NULL`,
		beforeUpgrade, afterUpgrade).Scan(&count)
	require.NoError(t, err)
	require.Equal(t, 2, count)

	require.NoError(t, migrator.Steps(-2))
	version, dirty, err := migrator.Version()
	require.NoError(t, err)
	require.Equal(t, uint(5), version)
	require.False(t, dirty)
	err = db.QueryRowContext(ctx, `SELECT count(*) FROM transactions WHERE id IN ($1, $2)`,
		beforeUpgrade, afterUpgrade).Scan(&count)
	require.NoError(t, err)
	require.Equal(t, 2, count)

	err = db.QueryRowContext(ctx, `
		SELECT count(*) FROM information_schema.columns
		WHERE table_schema = current_schema()
			AND table_name = 'transactions' AND column_name IN ('batch_id', 'batch_index')`).Scan(&count)
	require.NoError(t, err)
	require.Zero(t, count)
	var batchesExist bool
	require.NoError(t, db.QueryRowContext(ctx,
		`SELECT to_regclass('transaction_batches') IS NOT NULL`).Scan(&batchesExist))
	require.False(t, batchesExist)
}

func seedBatchMigrationData(t *testing.T, db *sql.DB) (portfolioID, assetID string) {
	t.Helper()
	portfolioID, assetID = uuid.NewString(), uuid.NewString()
	_, err := db.ExecContext(t.Context(), `
		INSERT INTO portfolios (id, name, created_at, updated_at)
		VALUES ($1, 'portfolio', now(), now())`, portfolioID)
	require.NoError(t, err)
	_, err = db.ExecContext(t.Context(), `
		INSERT INTO assets (id, name, symbol, currency, exchange, price, created_at, updated_at)
		VALUES ($1, 'Test asset', 'TEST', 'EUR', 'TEST', 2, now(), now())`, assetID)
	require.NoError(t, err)
	return portfolioID, assetID
}

func insertLegacyTransaction(t *testing.T, db *sql.DB, id, portfolioID, assetID string) {
	t.Helper()
	_, err := db.ExecContext(t.Context(), `
		INSERT INTO transactions
			(id, portfolio_id, asset_id, transaction_type, quantity, unit_price, currency, created_at, updated_at)
		VALUES ($1, $2, $3, 'BUY', 1, 2, 'EUR', now(), now())`, id, portfolioID, assetID)
	require.NoError(t, err)
}

func requireBatchMigrationConstraint(t *testing.T, err error, code, constraint string) {
	t.Helper()
	var pgErr *pgconn.PgError
	require.ErrorAs(t, err, &pgErr)
	require.Equal(t, code, pgErr.Code)
	require.Equal(t, constraint, pgErr.ConstraintName)
}

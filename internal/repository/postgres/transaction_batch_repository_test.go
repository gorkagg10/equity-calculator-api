package postgres_test

import (
	"database/sql"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/gorkagg10/equity-calculator-api/internal/domain"
	"github.com/gorkagg10/equity-calculator-api/internal/repository/postgres"
	"github.com/gorkagg10/equity-calculator-api/internal/service"
)

func TestTransactionBatchRepository(t *testing.T) {
	db := startDatabaseWithDriver(t, "postgres")
	ctx := t.Context()
	require.NoError(t, postgres.Migrate(db, "app-test", "migrations"))
	portfolio, asset := seedBatchMigrationData(t, db)
	portfolioID, assetID := uuid.MustParse(portfolio), uuid.MustParse(asset)
	otherPortfolioID := addStoreTestPortfolio(t, db)
	store := postgres.NewTransactionStore(db)
	at := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)

	execution := storeTestExecution(t, assetID, "9999999999.99999999")
	second := storeTestExecution(t, assetID, "0.00000001")
	request, err := json.Marshal(map[string]string{"quantity": execution.Quantity.String()})
	require.NoError(t, err)
	batch := service.StoredTransactionBatch{
		ID: uuid.New(), IdempotencyKey: uuid.New(), RequestPayload: request, CreatedAt: at,
	}
	firstPositionID := uuid.New()
	require.NoError(t, store.WithinTransaction(ctx, portfolioID, func(r service.TransactionRegistration) error {
		found, err := r.FindBatchByKey(ctx, batch.IdempotencyKey)
		require.NoError(t, err)
		require.Nil(t, found)

		assets, err := r.FindAssets(ctx, []uuid.UUID{assetID, uuid.New(), assetID})
		require.NoError(t, err)
		require.Equal(t, map[uuid.UUID]struct{}{assetID: {}}, assets)

		require.NoError(t, r.CreateBatch(ctx, batch))
		require.NoError(t, r.InsertTransactions(ctx, batch.ID, at, []service.RegistrationExecution{execution, second}))
		return r.UpsertPositions(ctx, at, []service.RegistrationPosition{
			{ID: firstPositionID, AssetID: assetID, Quantity: execution.Quantity, Currency: "EUR"},
		})
	}))

	require.NoError(t, store.WithinTransaction(ctx, portfolioID, func(r service.TransactionRegistration) error {
		found, err := r.FindBatchByKey(ctx, batch.IdempotencyKey)
		require.NoError(t, err)
		require.NotNil(t, found)
		require.Equal(t, batch.ID, found.ID)
		require.Equal(t, batch.IdempotencyKey, found.IdempotencyKey)
		require.JSONEq(t, string(batch.RequestPayload), string(found.RequestPayload))
		require.True(t, at.Equal(found.CreatedAt))

		balances, err := r.LoadPositions(ctx, []uuid.UUID{assetID, uuid.New()})
		require.NoError(t, err)
		require.Equal(t, map[uuid.UUID]domain.Quantity{assetID: execution.Quantity}, balances)

		result, err := r.LoadBatchResult(ctx, batch.ID)
		require.NoError(t, err)
		require.Equal(t, &service.TransactionBatchResult{
			BatchID: batch.ID,
			Transactions: []service.RegisteredTransaction{
				{ID: execution.ID, AssetID: assetID},
				{ID: second.ID, AssetID: assetID},
			},
		}, result)
		return r.UpsertPositions(ctx, at.Add(time.Hour), []service.RegistrationPosition{
			{ID: uuid.New(), AssetID: assetID, Quantity: second.Quantity, Currency: "USD"},
		})
	}))

	var quantity, price string
	require.NoError(t, db.QueryRowContext(ctx, `SELECT quantity::text, unit_price::text FROM transactions WHERE id = $1`,
		execution.ID).Scan(&quantity, &price))
	require.Equal(t, execution.Quantity.String(), quantity)
	require.Equal(t, execution.UnitPrice.String(), price)

	var positionID uuid.UUID
	var currency string
	var createdAt, updatedAt time.Time
	require.NoError(t, db.QueryRowContext(ctx, `
		SELECT id, quantity::text, currency, created_at, updated_at
		FROM positions WHERE portfolio_id = $1 AND asset_id = $2`, portfolioID, assetID).
		Scan(&positionID, &quantity, &currency, &createdAt, &updatedAt))
	require.Equal(t, firstPositionID, positionID)
	require.Equal(t, second.Quantity.String(), quantity)
	require.Equal(t, "EUR", currency)
	require.True(t, at.Equal(createdAt))
	require.True(t, at.Add(time.Hour).Equal(updatedAt))

	require.NoError(t, store.WithinTransaction(ctx, otherPortfolioID, func(r service.TransactionRegistration) error {
		found, err := r.FindBatchByKey(ctx, batch.IdempotencyKey)
		require.NoError(t, err)
		require.Nil(t, found)
		result, err := r.LoadBatchResult(ctx, batch.ID)
		require.NoError(t, err)
		require.Nil(t, result)
		balances, err := r.LoadPositions(ctx, []uuid.UUID{assetID})
		require.NoError(t, err)
		require.Empty(t, balances)
		return nil
	}))
	err = store.WithinTransaction(ctx, otherPortfolioID, func(r service.TransactionRegistration) error {
		return r.InsertTransactions(ctx, batch.ID, at, []service.RegistrationExecution{storeTestExecution(t, assetID, "1")})
	})
	require.ErrorContains(t, err, "does not belong to locked portfolio")

	single := storeTestExecution(t, assetID, "1")
	require.NoError(t, store.WithinTransaction(ctx, otherPortfolioID, func(r service.TransactionRegistration) error {
		return r.InsertTransactions(ctx, uuid.Nil, at, []service.RegistrationExecution{single})
	}))
	var unbatched bool
	require.NoError(t, db.QueryRowContext(ctx, `SELECT batch_id IS NULL AND batch_index IS NULL FROM transactions WHERE id = $1`,
		single.ID).Scan(&unbatched))
	require.True(t, unbatched)
}

func addStoreTestPortfolio(t *testing.T, db *sql.DB) uuid.UUID {
	t.Helper()
	id := uuid.New()
	_, err := db.ExecContext(t.Context(), `
		INSERT INTO portfolios (id, name, created_at, updated_at)
		VALUES ($1, 'other', now(), now())`, id)
	require.NoError(t, err)
	return id
}

func storeTestExecution(t *testing.T, assetID uuid.UUID, text string) service.RegistrationExecution {
	t.Helper()
	quantity, err := domain.ParseQuantity(text)
	require.NoError(t, err)
	price, err := domain.ParseUnitPrice("99999999999999.9999")
	require.NoError(t, err)
	return service.RegistrationExecution{
		ID: uuid.New(),
		TransactionBatchItem: domain.TransactionBatchItem{
			AssetID: assetID, Type: domain.BuyTransaction, Currency: "EUR", Quantity: quantity, UnitPrice: price,
		},
	}
}

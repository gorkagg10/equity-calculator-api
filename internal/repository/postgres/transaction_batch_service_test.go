package postgres_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/gorkagg10/equity-calculator-api/internal/domain"
	"github.com/gorkagg10/equity-calculator-api/internal/repository/postgres"
	"github.com/gorkagg10/equity-calculator-api/internal/service"
)

func TestTransactionBatchServiceWithPostgres(t *testing.T) {
	db := startDatabaseWithDriver(t, "postgres")
	require.NoError(t, postgres.Migrate(db, "app-test", "migrations"))
	portfolio, asset := seedBatchMigrationData(t, db)
	ctx := t.Context()
	portfolioID, assetID := uuid.MustParse(portfolio), uuid.MustParse(asset)
	newService := func() *service.Transaction {
		return service.NewTransaction(nil, nil, nil, nil,
			service.WithBatchRegistration(postgres.NewTransactionStore(db), func(currency string) bool { return currency == "EUR" }))
	}
	buy := storeTestExecution(t, assetID, "0.3").TransactionBatchItem
	command := service.AddTransactionBatchCommand{
		PortfolioID: portfolioID, IdempotencyKey: uuid.New(), Transactions: []domain.TransactionBatchItem{buy},
	}

	type outcome struct {
		result *service.TransactionBatchResult
		err    error
	}
	start := make(chan struct{})
	done := make(chan outcome, 2)
	batchService := newService()
	for range 2 {
		go func() {
			<-start
			result, err := batchService.AddBatch(ctx, command)
			done <- outcome{result, err}
		}()
	}
	close(start)
	first, second := <-done, <-done
	require.NoError(t, first.err)
	require.NoError(t, second.err)
	require.NotNil(t, first.result)
	require.Equal(t, first.result, second.result)

	sell := buy
	sell.Type = domain.SellTransaction
	sellCommand := service.AddTransactionBatchCommand{
		PortfolioID: portfolioID, IdempotencyKey: uuid.New(), Transactions: []domain.TransactionBatchItem{sell},
	}
	sold, err := batchService.AddBatch(ctx, sellCommand)
	require.NoError(t, err)
	var balance string
	require.NoError(t, db.QueryRowContext(ctx, `SELECT quantity::text FROM positions WHERE portfolio_id = $1 AND asset_id = $2`,
		portfolioID, assetID).Scan(&balance))
	require.Equal(t, "0.00000000", balance)

	// A new service instance must replay the persisted result even though
	// selling the same amount again would now overdraw the position.
	replayed, err := newService().AddBatch(ctx, sellCommand)
	require.NoError(t, err)
	require.Equal(t, sold, replayed)
	sellCommand.Transactions = []domain.TransactionBatchItem{buy}
	conflict, err := batchService.AddBatch(ctx, sellCommand)
	require.ErrorIs(t, err, service.ErrIdempotencyConflict)
	require.Nil(t, conflict)

	var batches, executions int
	require.NoError(t, db.QueryRowContext(ctx, `
		SELECT (SELECT count(*) FROM transaction_batches WHERE portfolio_id = $1),
		       (SELECT count(*) FROM transactions WHERE portfolio_id = $1)`, portfolioID).Scan(&batches, &executions))
	require.Equal(t, 2, batches)
	require.Equal(t, 2, executions)
}

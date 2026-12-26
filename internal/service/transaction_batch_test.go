package service_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/gorkagg10/equity-calculator-api/internal/domain"
	"github.com/gorkagg10/equity-calculator-api/internal/service"
)

func TestTransactionAddBatchWritesOrderedExecutionsAndFinalPositions(t *testing.T) {
	first, second := uuid.New(), uuid.New()
	store := &batchStoreStub{
		assets:   map[uuid.UUID]struct{}{first: {}, second: {}},
		balances: map[uuid.UUID]domain.Quantity{first: batchQuantity(t, "0.1")},
	}
	items := []domain.TransactionBatchItem{
		batchExecution(t, first, domain.BuyTransaction, "0.2", "EUR"),
		batchExecution(t, second, domain.BuyTransaction, "1", "USD"),
		batchExecution(t, first, domain.SellTransaction, "0.3", "USD"),
	}
	command := batchCommand(items...)

	got, err := newBatchTransaction(store).AddBatch(t.Context(), command)
	require.NoError(t, err)
	require.Equal(t, []string{"begin", "find batch", "find assets", "load positions", "create batch", "insert executions", "upsert positions", "commit"}, store.calls)
	require.Equal(t, command.PortfolioID, store.portfolioID)
	require.Equal(t, []uuid.UUID{first, second}, store.requestedAssets)
	require.Equal(t, store.requestedAssets, store.positionAssets)
	require.Equal(t, command.IdempotencyKey, store.key)
	require.Equal(t, command.IdempotencyKey, store.created.IdempotencyKey)
	require.Equal(t, got.BatchID, store.created.ID)
	require.Equal(t, got.BatchID, store.insertBatchID)
	require.Equal(t, store.created.CreatedAt, store.executionTime)
	require.Equal(t, store.created.CreatedAt, store.positionTime)
	require.NotEqual(t, uuid.Nil, got.BatchID)
	require.Len(t, got.Transactions, len(items))
	for i, item := range items {
		require.NotEqual(t, uuid.Nil, got.Transactions[i].ID)
		require.Equal(t, service.RegistrationExecution{ID: got.Transactions[i].ID, TransactionBatchItem: item}, store.executions[i])
		require.Equal(t, item.AssetID, got.Transactions[i].AssetID)
	}
	require.NotEqual(t, got.Transactions[0].ID, got.Transactions[2].ID)
	require.Len(t, store.positions, 2)
	require.Equal(t, first, store.positions[0].AssetID)
	require.Equal(t, "0", store.positions[0].Quantity.String())
	require.Equal(t, "EUR", store.positions[0].Currency)
	require.Equal(t, second, store.positions[1].AssetID)
	require.Equal(t, "1", store.positions[1].Quantity.String())
	require.Equal(t, "USD", store.positions[1].Currency)
}

func TestTransactionAddBatchReplayAndConflict(t *testing.T) {
	assetID := uuid.New()
	buy := batchExecution(t, assetID, domain.BuyTransaction, "4", "EUR")
	sell := batchExecution(t, assetID, domain.SellTransaction, "4", "EUR")
	initial := &batchStoreStub{assets: map[uuid.UUID]struct{}{assetID: {}}}
	command := batchCommand(buy, sell)
	original, err := newBatchTransaction(initial).AddBatch(t.Context(), command)
	require.NoError(t, err)

	equivalentBuy := batchExecution(t, assetID, domain.BuyTransaction, "4.000", "EUR")
	// Match JSONB's freedom to reformat the persisted document.
	saved := initial.created
	saved.RequestPayload = append([]byte("\n  "), saved.RequestPayload...)
	tests := []struct {
		name      string
		items     []domain.TransactionBatchItem
		wantErr   error
		wantCalls []string
	}{
		{"equivalent decimals replay without looking at holdings", []domain.TransactionBatchItem{equivalentBuy, sell}, nil,
			[]string{"begin", "find batch", "load result", "commit"}},
		{"reordering conflicts", []domain.TransactionBatchItem{sell, buy}, service.ErrIdempotencyConflict,
			[]string{"begin", "find batch", "rollback"}},
		{"different quantity conflicts", []domain.TransactionBatchItem{batchExecution(t, assetID, domain.BuyTransaction, "4.00000001", "EUR"), sell}, service.ErrIdempotencyConflict,
			[]string{"begin", "find batch", "rollback"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := &batchStoreStub{existing: &saved, originalResult: original}
			command.Transactions = tt.items
			got, err := newBatchTransaction(store).AddBatch(t.Context(), command)
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				require.Nil(t, got)
			} else {
				require.NoError(t, err)
				require.Equal(t, original, got)
				require.Equal(t, saved.ID, store.loadedBatchID)
			}
			require.Equal(t, tt.wantCalls, store.calls)
		})
	}
}

func TestTransactionAddBatchRejectsInvalidExecutionsBeforeWrites(t *testing.T) {
	asset, missing := uuid.New(), uuid.New()
	buy := batchExecution(t, asset, domain.BuyTransaction, "1", "EUR")
	tests := []struct {
		name  string
		items []domain.TransactionBatchItem
		err   error
		field string
		index int
		calls []string
	}{
		{"empty batch", nil, domain.ErrInvalidBatchSize, "", 0, nil},
		{"unsupported currency", []domain.TransactionBatchItem{buy, batchExecution(t, asset, domain.BuyTransaction, "1", "GBP")},
			domain.ErrUnsupportedCurrency, "currency", 1, nil},
		{"missing asset", []domain.TransactionBatchItem{buy, batchExecution(t, missing, domain.BuyTransaction, "1", "EUR")},
			domain.ErrAssetNotFound, "asset_id", 1, []string{"begin", "find batch", "find assets", "rollback"}},
		{"intermediate oversell", []domain.TransactionBatchItem{buy, batchExecution(t, asset, domain.SellTransaction, "2", "EUR"), buy},
			domain.ErrInsufficientPosition, "quantity", 1, []string{"begin", "find batch", "find assets", "load positions", "rollback"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := &batchStoreStub{assets: map[uuid.UUID]struct{}{asset: {}}}
			got, err := newBatchTransaction(store).AddBatch(t.Context(), batchCommand(tt.items...))
			require.ErrorIs(t, err, tt.err)
			require.Nil(t, got)
			require.Equal(t, tt.calls, store.calls)
			if tt.field != "" {
				var itemErr *domain.TransactionBatchItemError
				require.ErrorAs(t, err, &itemErr)
				require.Equal(t, tt.field, itemErr.Field)
				require.Equal(t, tt.index, itemErr.Index)
			}
		})
	}
}

func TestTransactionAddBatchPropagatesStoreFailuresWithoutReturningSuccess(t *testing.T) {
	asset := uuid.New()
	command := batchCommand(batchExecution(t, asset, domain.BuyTransaction, "1", "EUR"))
	for _, step := range []string{"begin", "find batch", "find assets", "load positions", "create batch", "insert executions", "upsert positions", "commit", "load result"} {
		t.Run(step, func(t *testing.T) {
			store := &batchStoreStub{assets: map[uuid.UUID]struct{}{asset: {}}, failAt: step}
			if step == "load result" {
				store.existing = &service.StoredTransactionBatch{ID: uuid.New(),
					RequestPayload: []byte(`{"transactions":[{"currency":"EUR","quantity":"1","unit_price":"2","transaction_type":"BUY","asset_id":"` + asset.String() + `"}]}`)}
			}
			got, err := newBatchTransaction(store).AddBatch(t.Context(), command)
			require.ErrorIs(t, err, errBatchStoreStub)
			require.Nil(t, got)
		})
	}
}

func newBatchTransaction(store service.TransactionStore) *service.Transaction {
	return service.NewTransaction(nil, nil, nil, nil, service.WithBatchRegistration(store, func(currency string) bool {
		return currency == "EUR" || currency == "USD"
	}))
}

func batchCommand(items ...domain.TransactionBatchItem) service.AddTransactionBatchCommand {
	return service.AddTransactionBatchCommand{PortfolioID: uuid.New(), IdempotencyKey: uuid.New(), Transactions: items}
}

func batchExecution(t *testing.T, assetID uuid.UUID, direction, quantity, currency string) domain.TransactionBatchItem {
	t.Helper()
	price, err := domain.ParseUnitPrice("2.00")
	require.NoError(t, err)
	return domain.TransactionBatchItem{
		AssetID: assetID, Type: direction, Quantity: batchQuantity(t, quantity), UnitPrice: price, Currency: currency,
	}
}

func batchQuantity(t *testing.T, text string) domain.Quantity {
	t.Helper()
	quantity, err := domain.ParseQuantity(text)
	require.NoError(t, err)
	return quantity
}

var errBatchStoreStub = errors.New("batch store failed")

type batchStoreStub struct {
	calls                           []string
	failAt                          string
	portfolioID, key                uuid.UUID
	insertBatchID, loadedBatchID    uuid.UUID
	executionTime, positionTime     time.Time
	requestedAssets, positionAssets []uuid.UUID
	existing                        *service.StoredTransactionBatch
	originalResult                  *service.TransactionBatchResult
	assets                          map[uuid.UUID]struct{}
	balances                        map[uuid.UUID]domain.Quantity
	created                         service.StoredTransactionBatch
	executions                      []service.RegistrationExecution
	positions                       []service.RegistrationPosition
}

func (s *batchStoreStub) call(step string) error {
	s.calls = append(s.calls, step)
	if s.failAt == step {
		return errBatchStoreStub
	}
	return nil
}

func (s *batchStoreStub) WithinTransaction(_ context.Context, portfolioID uuid.UUID, register func(service.TransactionRegistration) error) error {
	s.portfolioID = portfolioID
	if err := s.call("begin"); err != nil {
		return err
	}
	if err := register(s); err != nil {
		s.calls = append(s.calls, "rollback")
		return err
	}
	return s.call("commit")
}

func (s *batchStoreStub) FindBatchByKey(_ context.Context, key uuid.UUID) (*service.StoredTransactionBatch, error) {
	s.key = key
	return s.existing, s.call("find batch")
}

func (s *batchStoreStub) FindAssets(_ context.Context, assetIDs []uuid.UUID) (map[uuid.UUID]struct{}, error) {
	s.requestedAssets = assetIDs
	return s.assets, s.call("find assets")
}

func (s *batchStoreStub) LoadPositions(_ context.Context, assetIDs []uuid.UUID) (map[uuid.UUID]domain.Quantity, error) {
	s.positionAssets = assetIDs
	return s.balances, s.call("load positions")
}

func (s *batchStoreStub) CreateBatch(_ context.Context, batch service.StoredTransactionBatch) error {
	s.created = batch
	return s.call("create batch")
}

func (s *batchStoreStub) InsertTransactions(_ context.Context, batchID uuid.UUID, at time.Time, executions []service.RegistrationExecution) error {
	s.insertBatchID, s.executionTime, s.executions = batchID, at, executions
	return s.call("insert executions")
}

func (s *batchStoreStub) UpsertPositions(_ context.Context, at time.Time, positions []service.RegistrationPosition) error {
	s.positionTime, s.positions = at, positions
	return s.call("upsert positions")
}

func (s *batchStoreStub) LoadBatchResult(_ context.Context, batchID uuid.UUID) (*service.TransactionBatchResult, error) {
	s.loadedBatchID = batchID
	return s.originalResult, s.call("load result")
}

package domain_test

import (
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/gorkagg10/equity-calculator-api/internal/domain"
)

func TestNewTransactionBatchValidation(t *testing.T) {
	id, portfolio, asset := uuid.New(), uuid.New(), uuid.New()
	now := time.Now()
	supports := func(currency string) bool { return currency == "EUR" }
	valid := batchItem(t, asset, domain.BuyTransaction, "1")
	invalidItem := func(change func(*domain.TransactionBatchItem)) []domain.TransactionBatchItem {
		invalid := valid
		change(&invalid)
		return []domain.TransactionBatchItem{valid, invalid}
	}

	tests := []struct {
		name          string
		items         []domain.TransactionBatchItem
		id, portfolio uuid.UUID
		policy        domain.ExecutionCurrencyPolicy
		wantErr       error
		field         string
	}{
		{name: "one item", items: []domain.TransactionBatchItem{valid}, id: id, portfolio: portfolio, policy: supports},
		{name: "100 items", items: slices.Repeat([]domain.TransactionBatchItem{valid}, 100), id: id, portfolio: portfolio, policy: supports},
		{name: "empty", id: id, portfolio: portfolio, policy: supports, wantErr: domain.ErrInvalidBatchSize},
		{name: "101 items", items: slices.Repeat([]domain.TransactionBatchItem{valid}, 101), id: id, portfolio: portfolio, policy: supports, wantErr: domain.ErrInvalidBatchSize},
		{name: "nil batch ID", items: []domain.TransactionBatchItem{valid}, portfolio: portfolio, policy: supports, wantErr: domain.ErrInvalidBatchID},
		{name: "nil portfolio ID", items: []domain.TransactionBatchItem{valid}, id: id, policy: supports, wantErr: domain.ErrInvalidBatchPortfolioID},
		{name: "no currency policy", items: []domain.TransactionBatchItem{valid}, id: id, portfolio: portfolio, wantErr: domain.ErrExecutionCurrencyPolicyRequired},
		{name: "nil asset", items: invalidItem(func(i *domain.TransactionBatchItem) { i.AssetID = uuid.Nil }), id: id, portfolio: portfolio, policy: supports, wantErr: domain.ErrInvalidBatchAssetID, field: "asset_id"},
		{name: "invalid type", items: invalidItem(func(i *domain.TransactionBatchItem) { i.Type = "buy" }), id: id, portfolio: portfolio, policy: supports, wantErr: domain.ErrInvalidTransactionType, field: "transaction_type"},
		{name: "zero quantity", items: invalidItem(func(i *domain.TransactionBatchItem) { i.Quantity = domain.Quantity{} }), id: id, portfolio: portfolio, policy: supports, wantErr: domain.ErrInvalidQuantity, field: "quantity"},
		{name: "zero price", items: invalidItem(func(i *domain.TransactionBatchItem) { i.UnitPrice = domain.UnitPrice{} }), id: id, portfolio: portfolio, policy: supports, wantErr: domain.ErrInvalidUnitPrice, field: "unit_price"},
		{name: "unsupported currency", items: invalidItem(func(i *domain.TransactionBatchItem) { i.Currency = "USD" }), id: id, portfolio: portfolio, policy: supports, wantErr: domain.ErrUnsupportedCurrency, field: "currency"},
		{name: "blank currency even with permissive policy", items: invalidItem(func(i *domain.TransactionBatchItem) { i.Currency = " " }), id: id, portfolio: portfolio, policy: func(string) bool { return true }, wantErr: domain.ErrUnsupportedCurrency, field: "currency"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := domain.NewTransactionBatch(tt.id, tt.portfolio, tt.items, now, tt.policy)
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				require.Nil(t, got)
				if tt.field != "" {
					requireBatchItemError(t, err, 1, tt.field)
				}
				return
			}
			require.NoError(t, err)
			require.Equal(t, id, got.ID())
			require.Equal(t, portfolio, got.PortfolioID())
			require.Equal(t, now, got.CreatedAt())
			require.Equal(t, tt.items, got.Transactions())
		})
	}
}

func TestTransactionBatchApply(t *testing.T) {
	asset, otherAsset, untouched := uuid.New(), uuid.New(), uuid.New()
	buy := func(id uuid.UUID, quantity string) domain.TransactionBatchItem {
		return batchItem(t, id, domain.BuyTransaction, quantity)
	}
	sell := func(quantity string) domain.TransactionBatchItem {
		return batchItem(t, asset, domain.SellTransaction, quantity)
	}
	tests := []struct {
		name, start string
		items       []domain.TransactionBatchItem
		want        map[uuid.UUID]string
		wantErr     error
		index       int
	}{
		{
			name: "ordered executions with repeated and distinct assets", start: "5",
			items: []domain.TransactionBatchItem{buy(asset, "4"), buy(otherAsset, "0.1"), sell("7"), buy(asset, "3")},
			want:  map[uuid.UUID]string{asset: "5", otherAsset: "0.1"},
		},
		{
			name: "intermediate oversell cannot be netted", start: "5",
			items:   []domain.TransactionBatchItem{buy(otherAsset, "1"), sell("7"), buy(asset, "4")},
			wantErr: domain.ErrInsufficientPosition, index: 1,
		},
		{
			name: "intermediate overflow cannot be netted", start: "9999999999.99999999",
			items:   []domain.TransactionBatchItem{buy(asset, "0.00000001"), sell("0.00000001")},
			wantErr: domain.ErrPositionQuantityOverflow, index: 0,
		},
		{
			name:  "exact liquidation from absent position",
			items: []domain.TransactionBatchItem{buy(asset, "0.1"), buy(asset, "0.2"), sell("0.3")},
			want:  map[uuid.UUID]string{asset: "0"},
		},
		{
			name:    "selling from absent position",
			items:   []domain.TransactionBatchItem{sell("0.00000001")},
			wantErr: domain.ErrInsufficientPosition, index: 0,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			holding := mustQuantity(t, "9")
			start := map[uuid.UUID]domain.Quantity{untouched: holding}
			if tt.start != "" {
				start[asset] = mustQuantity(t, tt.start)
			}
			batch, err := domain.NewTransactionBatch(uuid.New(), uuid.New(), tt.items, time.Now(), func(string) bool { return true })
			require.NoError(t, err)
			got, err := batch.Apply(start)
			require.Equal(t, holding, start[untouched])
			require.NotContains(t, start, otherAsset)
			if tt.start == "" {
				require.NotContains(t, start, asset)
			} else {
				require.Equal(t, tt.start, start[asset].String())
			}
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				requireBatchItemError(t, err, tt.index, "quantity")
				require.Nil(t, got)
				return
			}
			require.NoError(t, err)
			require.Len(t, got, len(tt.want))
			for assetID, want := range tt.want {
				require.Contains(t, got, assetID)
				require.Equal(t, want, got[assetID].String())
			}
		})
	}
}

func TestTransactionBatchOwnsItsTransactions(t *testing.T) {
	item := batchItem(t, uuid.New(), domain.BuyTransaction, "1")
	items := []domain.TransactionBatchItem{item}
	batch, err := domain.NewTransactionBatch(uuid.New(), uuid.New(), items, time.Now(), func(string) bool {
		items[0].Quantity = domain.Quantity{}
		return true
	})
	require.NoError(t, err)
	items[0].Type = domain.SellTransaction
	fromBatch := batch.Transactions()
	fromBatch[0].Currency = "USD"
	require.Equal(t, []domain.TransactionBatchItem{item}, batch.Transactions())
}

func batchItem(t *testing.T, assetID uuid.UUID, direction, quantity string) domain.TransactionBatchItem {
	t.Helper()
	price, err := domain.ParseUnitPrice("2")
	require.NoError(t, err)
	return domain.TransactionBatchItem{
		AssetID: assetID, Type: direction, Quantity: mustQuantity(t, quantity), UnitPrice: price, Currency: "EUR",
	}
}

func requireBatchItemError(t *testing.T, err error, index int, field string) {
	t.Helper()
	var itemErr *domain.TransactionBatchItemError
	require.ErrorAs(t, err, &itemErr)
	require.Equal(t, index, itemErr.Index)
	require.Equal(t, field, itemErr.Field)
}

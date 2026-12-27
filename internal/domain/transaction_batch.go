package domain

import (
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
)

const maxTransactionBatchSize = 100

type ExecutionCurrencyPolicy func(currency string) bool

// TransactionBatch owns the ordered executions for one portfolio.
type TransactionBatch struct {
	id           uuid.UUID
	portfolioID  uuid.UUID
	transactions []TransactionBatchItem
	createdAt    time.Time
}

func NewTransactionBatch(
	id, portfolioID uuid.UUID,
	transactions []TransactionBatchItem,
	createdAt time.Time,
	supportsCurrency ExecutionCurrencyPolicy,
) (*TransactionBatch, error) {
	switch {
	case id == uuid.Nil:
		return nil, ErrInvalidBatchID
	case portfolioID == uuid.Nil:
		return nil, ErrInvalidBatchPortfolioID
	case len(transactions) < 1 || len(transactions) > maxTransactionBatchSize:
		return nil, ErrInvalidBatchSize
	case supportsCurrency == nil:
		return nil, ErrExecutionCurrencyPolicyRequired
	}
	ownedTransactions := slices.Clone(transactions)
	for index, item := range ownedTransactions {
		switch {
		case item.AssetID == uuid.Nil:
			return nil, &TransactionBatchItemError{Index: index, Field: "asset_id", Err: ErrInvalidBatchAssetID}
		case item.Type != BuyTransaction && item.Type != SellTransaction:
			return nil, &TransactionBatchItemError{Index: index, Field: "transaction_type", Err: ErrInvalidTransactionType}
		case item.Quantity.IsZero():
			return nil, &TransactionBatchItemError{Index: index, Field: "quantity", Err: ErrInvalidQuantity}
		case item.UnitPrice.IsZero():
			return nil, &TransactionBatchItemError{Index: index, Field: "unit_price", Err: ErrInvalidUnitPrice}
		case strings.TrimSpace(item.Currency) == "" || !supportsCurrency(item.Currency):
			return nil, &TransactionBatchItemError{Index: index, Field: "currency", Err: ErrUnsupportedCurrency}
		}
	}
	return &TransactionBatch{
		id:           id,
		portfolioID:  portfolioID,
		transactions: ownedTransactions,
		createdAt:    createdAt,
	}, nil
}

func (b *TransactionBatch) ID() uuid.UUID          { return b.id }
func (b *TransactionBatch) PortfolioID() uuid.UUID { return b.portfolioID }
func (b *TransactionBatch) CreatedAt() time.Time   { return b.createdAt }

func (b *TransactionBatch) Transactions() []TransactionBatchItem {
	return slices.Clone(b.transactions)
}

// Apply returns final balances for affected assets without changing the input.
// An absent starting balance is zero. On failure it returns no balances.
func (b *TransactionBatch) Apply(startingBalances map[uuid.UUID]Quantity) (map[uuid.UUID]Quantity, error) {
	balances := make(map[uuid.UUID]Quantity, len(b.transactions))
	for index, item := range b.transactions {
		balance, applied := balances[item.AssetID]
		if !applied {
			balance = startingBalances[item.AssetID]
		}
		next, err := applyExactPositionQuantity(balance, item)
		if err != nil {
			return nil, &TransactionBatchItemError{Index: index, Field: "quantity", Err: err}
		}
		balances[item.AssetID] = next
	}
	return balances, nil
}

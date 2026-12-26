package domain

import (
	"errors"
	"fmt"
)

var (
	ErrInvalidTransactionType          = errors.New("transaction type must be BUY or SELL")
	ErrInvalidQuantity                 = errors.New("invalid quantity")
	ErrInvalidUnitPrice                = errors.New("invalid unit price")
	ErrUnsupportedCurrency             = errors.New("unsupported execution currency")
	ErrExecutionCurrencyPolicyRequired = errors.New("execution currency policy is required")
	ErrInvalidBatchSize                = errors.New("batch must contain between 1 and 100 transactions")
	ErrInvalidBatchID                  = errors.New("batch ID must not be nil")
	ErrInvalidBatchPortfolioID         = errors.New("portfolio ID must not be nil")
	ErrInvalidBatchAssetID             = errors.New("asset ID must not be nil")
	ErrInsufficientPosition            = errors.New("insufficient position quantity")
	ErrPositionQuantityOverflow        = errors.New("position quantity exceeds storage range")
)

// TransactionBatchItemError identifies the zero-based item and field that failed.
type TransactionBatchItemError struct {
	Index int
	Field string
	Err   error
}

func (e *TransactionBatchItemError) Error() string {
	return fmt.Sprintf("transaction %d, %s: %v", e.Index, e.Field, e.Err)
}

func (e *TransactionBatchItemError) Unwrap() error {
	return e.Err
}

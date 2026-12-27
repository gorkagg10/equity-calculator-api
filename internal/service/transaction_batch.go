package service

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/gorkagg10/equity-calculator-api/internal/domain"
)

type AddTransactionBatchCommand struct {
	PortfolioID uuid.UUID
	// IdempotencyKey is parsed from the required header by the caller.
	IdempotencyKey uuid.UUID
	Transactions   []domain.TransactionBatchItem
}

func (t *Transaction) AddBatch(ctx context.Context, command AddTransactionBatchCommand) (*TransactionBatchResult, error) {
	if t.registrationStore == nil {
		return nil, ErrBatchRegistrationNotConfigured
	}
	batch, err := domain.NewTransactionBatch(uuid.New(), command.PortfolioID, command.Transactions, time.Now().UTC(), t.supportsCurrency)
	if err != nil {
		return nil, fmt.Errorf("validating transaction batch: %w", err)
	}
	items := batch.Transactions()
	normalized := normalizeTransactionBatch(items)

	var result *TransactionBatchResult
	err = t.registrationStore.WithinTransaction(ctx, batch.PortfolioID(), func(registration TransactionRegistration) error {
		existing, err := registration.FindBatchByKey(ctx, command.IdempotencyKey)
		if err != nil {
			return fmt.Errorf("checking transaction batch key: %w", err)
		}
		if existing != nil {
			result, err = replayTransactionBatch(ctx, registration, existing, normalized)
			return err
		}
		result, err = registerTransactionBatch(ctx, registration, batch, items, command.IdempotencyKey, normalized)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("adding transaction batch: %w", err)
	}
	return result, nil
}

// The payload is internal. Canonical decimal strings preserve exact values
// across a JSONB round trip; slice order is significant for idempotency.
type normalizedTransactionBatch struct {
	Transactions []normalizedExecution `json:"transactions"`
}

type normalizedExecution struct {
	AssetID   uuid.UUID `json:"asset_id"`
	Type      string    `json:"transaction_type"`
	Quantity  string    `json:"quantity"`
	UnitPrice string    `json:"unit_price"`
	Currency  string    `json:"currency"`
}

func normalizeTransactionBatch(items []domain.TransactionBatchItem) normalizedTransactionBatch {
	payload := normalizedTransactionBatch{Transactions: make([]normalizedExecution, len(items))}
	for index, item := range items {
		payload.Transactions[index] = normalizedExecution{
			AssetID: item.AssetID, Type: item.Type, Quantity: item.Quantity.String(),
			UnitPrice: item.UnitPrice.String(), Currency: item.Currency,
		}
	}
	return payload
}

func replayTransactionBatch(
	ctx context.Context,
	registration TransactionRegistration,
	existing *StoredTransactionBatch,
	requested normalizedTransactionBatch,
) (*TransactionBatchResult, error) {
	var saved normalizedTransactionBatch
	if err := json.Unmarshal(existing.RequestPayload, &saved); err != nil {
		return nil, fmt.Errorf("decoding stored transaction batch: %w", err)
	}
	if len(saved.Transactions) == 0 {
		return nil, fmt.Errorf("stored transaction batch %s has no executions", existing.ID)
	}
	if !slices.Equal(saved.Transactions, requested.Transactions) {
		return nil, ErrIdempotencyConflict
	}

	result, err := registration.LoadBatchResult(ctx, existing.ID)
	if err != nil {
		return nil, fmt.Errorf("loading original transaction batch result: %w", err)
	}
	if result == nil || len(result.Transactions) != len(saved.Transactions) {
		return nil, fmt.Errorf("stored transaction batch %s has an incomplete result", existing.ID)
	}
	return result, nil
}

func registerTransactionBatch(
	ctx context.Context,
	registration TransactionRegistration,
	batch *domain.TransactionBatch,
	items []domain.TransactionBatchItem,
	key uuid.UUID,
	normalized normalizedTransactionBatch,
) (*TransactionBatchResult, error) {
	assetIDs := make([]uuid.UUID, 0, len(items))
	firstCurrencies := make(map[uuid.UUID]string, len(items))
	for _, item := range items {
		if _, seen := firstCurrencies[item.AssetID]; !seen {
			assetIDs = append(assetIDs, item.AssetID)
			firstCurrencies[item.AssetID] = item.Currency
		}
	}

	assets, err := registration.FindAssets(ctx, assetIDs)
	if err != nil {
		return nil, fmt.Errorf("loading transaction batch assets: %w", err)
	}
	for index, item := range items {
		if _, found := assets[item.AssetID]; !found {
			return nil, &domain.TransactionBatchItemError{Index: index, Field: "asset_id", Err: domain.ErrAssetNotFound}
		}
	}

	startingBalances, err := registration.LoadPositions(ctx, assetIDs)
	if err != nil {
		return nil, fmt.Errorf("loading transaction batch balances: %w", err)
	}
	finalBalances, err := batch.Apply(startingBalances)
	if err != nil {
		return nil, fmt.Errorf("applying transaction batch: %w", err)
	}

	payload, err := json.Marshal(normalized)
	if err != nil {
		return nil, fmt.Errorf("encoding normalized transaction batch: %w", err)
	}
	if err := registration.CreateBatch(ctx, StoredTransactionBatch{
		ID: batch.ID(), IdempotencyKey: key, RequestPayload: payload, CreatedAt: batch.CreatedAt(),
	}); err != nil {
		return nil, fmt.Errorf("saving transaction batch: %w", err)
	}

	executions := make([]RegistrationExecution, len(items))
	result := &TransactionBatchResult{BatchID: batch.ID(), Transactions: make([]RegisteredTransaction, len(items))}
	for index, item := range items {
		id := uuid.New()
		executions[index] = RegistrationExecution{ID: id, TransactionBatchItem: item}
		result.Transactions[index] = RegisteredTransaction{ID: id, AssetID: item.AssetID}
	}
	if err := registration.InsertTransactions(ctx, batch.ID(), batch.CreatedAt(), executions); err != nil {
		return nil, fmt.Errorf("saving transaction batch executions: %w", err)
	}

	positions := make([]RegistrationPosition, 0, len(assetIDs))
	for _, assetID := range assetIDs {
		positions = append(positions, RegistrationPosition{
			ID: uuid.New(), AssetID: assetID, Quantity: finalBalances[assetID], Currency: firstCurrencies[assetID],
		})
	}
	if err := registration.UpsertPositions(ctx, batch.CreatedAt(), positions); err != nil {
		return nil, fmt.Errorf("saving transaction batch positions: %w", err)
	}
	return result, nil
}

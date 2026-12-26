package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/gorkagg10/equity-calculator-api/internal/domain"
)

var ErrAllocationUnavailable = errors.New("portfolio allocation cannot be valued")

type PortfolioAllocation struct {
	PortfolioID   uuid.UUID         `json:"portfolio_id"`
	TotalValueEUR float64           `json:"total_value_eur"`
	Assets        []AssetAllocation `json:"assets"`
}

type AssetAllocation struct {
	AssetID    uuid.UUID `json:"asset_id"`
	PositionID uuid.UUID `json:"position_id"`
	ValueEUR   float64   `json:"value_eur"`
	Percentage float64   `json:"percentage"`
}

func (p *Portfolio) Allocation(ctx context.Context, portfolioID uuid.UUID) (PortfolioAllocation, error) {
	if _, err := p.repository.FindByID(ctx, portfolioID); err != nil {
		return PortfolioAllocation{}, err
	}
	positions, err := p.valuationPositions.LoadValuationPositions(ctx, portfolioID, nil)
	if err != nil {
		return PortfolioAllocation{}, err
	}

	return calculateAllocation(portfolioID, positions)
}

func calculateAllocation(portfolioID uuid.UUID, positions map[uuid.UUID]domain.ValuationPosition) (PortfolioAllocation, error) {
	allocation := PortfolioAllocation{
		PortfolioID: portfolioID,
		Assets:      make([]AssetAllocation, 0, len(positions)),
	}
	for _, position := range positions {
		var valueEUR float64
		if position.Quantity != 0 {
			valueEUR = position.Quantity * (position.Price * position.RateToEUR)
		}
		if !finiteNonnegative(position.Quantity) || !finiteNonnegative(valueEUR) ||
			(position.Quantity > 0 && valueEUR == 0) {
			return PortfolioAllocation{}, fmt.Errorf("%w: invalid price, holdings or exchange rate for position %s", ErrAllocationUnavailable, position.ID)
		}
		allocation.Assets = append(allocation.Assets, AssetAllocation{
			AssetID: position.AssetID, PositionID: position.ID, ValueEUR: valueEUR,
		})
	}
	slices.SortFunc(allocation.Assets, func(a, b AssetAllocation) int {
		return compareAssetIDs(a.AssetID, b.AssetID)
	})
	for _, asset := range allocation.Assets {
		allocation.TotalValueEUR += asset.ValueEUR
	}
	if !finiteNonnegative(allocation.TotalValueEUR) {
		return PortfolioAllocation{}, fmt.Errorf("%w: total exceeds the supported range", ErrAllocationUnavailable)
	}
	if allocation.TotalValueEUR > 0 {
		for i := range allocation.Assets {
			asset := &allocation.Assets[i]
			asset.Percentage = asset.ValueEUR / allocation.TotalValueEUR * 100
		}
	}
	return allocation, nil
}

func compareAssetIDs(a, b uuid.UUID) int {
	return bytes.Compare(a[:], b[:])
}

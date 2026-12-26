package service

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/google/uuid"
	"github.com/gorkagg10/equity-calculator-api/internal/domain"
)

var (
	ErrInvalidRebalance     = errors.New("invalid rebalance targets")
	ErrRebalanceUnavailable = errors.New("rebalance cannot be calculated")
)

type RebalanceTarget struct {
	PositionID uuid.UUID `json:"position_id"`
	Percentage *float64  `json:"percentage"`
}

type RebalanceRequest struct {
	Targets             []RebalanceTarget `json:"targets"`
	InvestmentAmountEUR *float64          `json:"investment_amount_eur,omitempty"`
}

type RebalancePurchase struct {
	PositionID uuid.UUID `json:"position_id"`
	AssetID    uuid.UUID `json:"asset_id"`
	Ticker     string    `json:"ticker"`
	Name       string    `json:"name"`
	Quantity   float64   `json:"quantity"`
	Amount     float64   `json:"amount"`
	Currency   string    `json:"currency"`
}

func (p *Portfolio) Rebalance(ctx context.Context, portfolioID uuid.UUID, request RebalanceRequest) ([]RebalancePurchase, error) {
	targets := request.Targets
	budget := request.InvestmentAmountEUR
	if budget != nil && !finiteNonnegative(*budget) {
		return nil, fmt.Errorf("%w: investment_amount_eur must be a nonnegative finite amount", ErrInvalidRebalance)
	}
	ids := make([]uuid.UUID, 0, len(targets))
	seen := make(map[uuid.UUID]bool, len(targets))
	var totalPercentage float64
	for _, target := range targets {
		if target.PositionID == uuid.Nil || seen[target.PositionID] || target.Percentage == nil ||
			!finiteNonnegative(*target.Percentage) || *target.Percentage > 100 {
			return nil, fmt.Errorf("%w: each position needs a unique ID and a percentage between 0 and 100", ErrInvalidRebalance)
		}
		seen[target.PositionID] = true
		ids = append(ids, target.PositionID)
		totalPercentage += *target.Percentage
	}
	if math.Abs(totalPercentage-100) > 1e-8 {
		return nil, fmt.Errorf("%w: percentages must sum to 100", ErrInvalidRebalance)
	}

	positions, err := p.valuationPositions.LoadValuationPositions(ctx, portfolioID, ids)
	if err != nil {
		return nil, err
	}

	// The highest current value divided by its target weight sets the
	// smallest final total that reaches every target without selling.
	var finalTotalEUR, currentTotalEUR float64
	currentValuesEUR := make([]float64, len(targets))
	for i, target := range targets {
		position, ok := positions[target.PositionID]
		if !ok {
			return nil, fmt.Errorf("%w: %s", domain.ErrPositionNotFound, target.PositionID)
		}
		unitPriceEUR := position.Price * position.RateToEUR
		if !finiteNonnegative(position.Quantity) || !finiteNonnegative(unitPriceEUR) || unitPriceEUR == 0 {
			return nil, fmt.Errorf("%w: price or exchange rate unavailable, or invalid holdings for position %s", ErrRebalanceUnavailable, target.PositionID)
		}
		currentValueEUR := position.Quantity * unitPriceEUR
		currentValuesEUR[i] = currentValueEUR
		currentTotalEUR += currentValueEUR
		if budget != nil {
			continue
		}
		if *target.Percentage == 0 {
			if position.Quantity > 0 {
				return nil, fmt.Errorf("%w: a nonempty position cannot reach 0%% with purchases alone (%s)", ErrRebalanceUnavailable, target.PositionID)
			}
			continue
		}
		weight := *target.Percentage / totalPercentage
		finalTotalEUR = math.Max(finalTotalEUR, currentValueEUR/weight)
	}
	if budget != nil {
		finalTotalEUR = currentTotalEUR + *budget
	} else if finalTotalEUR == 0 {
		return nil, fmt.Errorf("%w: a portfolio with no holdings requires an investment budget", ErrRebalanceUnavailable)
	}
	if !finiteNonnegative(finalTotalEUR) {
		return nil, fmt.Errorf("%w: target valuation exceeds the supported range", ErrRebalanceUnavailable)
	}

	deficits := make([]float64, len(targets))
	for i, target := range targets {
		weight := *target.Percentage / totalPercentage
		deficits[i] = math.Max(0, finalTotalEUR*weight-currentValuesEUR[i])
	}
	var threshold float64
	if budget != nil {
		threshold = purchaseThreshold(deficits, *budget)
	}

	purchases := make([]RebalancePurchase, 0, len(targets))
	for i, target := range targets {
		position := positions[target.PositionID]
		purchaseEUR := math.Max(0, deficits[i]-threshold)
		quantity := purchaseEUR / (position.Price * position.RateToEUR)
		if budget == nil && quantity <= position.Quantity*1e-15 {
			quantity = 0
		}
		amount := quantity * position.Price
		if !finiteNonnegative(quantity) || !finiteNonnegative(amount) {
			return nil, fmt.Errorf("%w: purchase exceeds the supported range", ErrRebalanceUnavailable)
		}
		purchases = append(purchases, RebalancePurchase{
			PositionID: position.ID, AssetID: position.AssetID,
			Ticker: position.Symbol, Name: position.Name,
			Quantity: quantity, Amount: amount, Currency: position.Currency,
		})
	}
	return purchases, nil
}

// Reduce the largest deficits first. A shared threshold minimizes the sum of
// squared deviations from the desired final weights while spending the budget.
func purchaseThreshold(deficits []float64, budget float64) float64 {
	sorted := slices.Clone(deficits)
	slices.Sort(sorted)
	for i := len(sorted) - 1; i > 0; i-- {
		count := float64(len(sorted) - i)
		cost := (sorted[i] - sorted[i-1]) * count
		if budget <= cost {
			return sorted[i] - budget/count
		}
		budget -= cost
	}
	return math.Max(0, sorted[0]-budget/float64(len(sorted)))
}

func finiteNonnegative(value float64) bool {
	return value >= 0 && !math.IsInf(value, 0)
}

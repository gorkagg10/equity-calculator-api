package service

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/gorkagg10/equity-calculator-api/internal/domain"
)

type ValuationPositions interface {
	// A nil positionIDs slice loads every position in the portfolio.
	LoadValuationPositions(ctx context.Context, portfolioID uuid.UUID, positionIDs []uuid.UUID) (map[uuid.UUID]domain.ValuationPosition, error)
}

type Portfolio struct {
	repository         domain.PortfolioRepository
	valuationPositions ValuationPositions
}

func NewPortfolio(repository domain.PortfolioRepository, valuationPositions ValuationPositions) *Portfolio {
	return &Portfolio{
		repository:         repository,
		valuationPositions: valuationPositions,
	}
}

func (p *Portfolio) AddPortfolio(ctx context.Context, name string) (*domain.Portfolio, error) {
	portfolio, err := domain.NewPortfolio(
		uuid.New(),
		name,
		time.Now().UTC(),
		time.Now().UTC(),
	)
	if err != nil {
		return nil, err
	}
	if err = p.repository.AddPortfolio(ctx, portfolio); err != nil {
		return nil, err
	}
	return portfolio, nil
}

type PortfolioDetails struct {
	Portfolio  *domain.Portfolio
	Positions  []domain.ValuationPosition
	Allocation *PortfolioAllocation
}

func (p *Portfolio) Get(ctx context.Context, portfolioID uuid.UUID) (PortfolioDetails, error) {
	portfolio, err := p.repository.FindByID(ctx, portfolioID)
	if err != nil {
		return PortfolioDetails{}, err
	}
	positions, err := p.valuationPositions.LoadValuationPositions(ctx, portfolioID, nil)
	if err != nil {
		return PortfolioDetails{}, err
	}

	details := PortfolioDetails{
		Portfolio: portfolio,
		Positions: make([]domain.ValuationPosition, 0, len(positions)),
	}
	for _, position := range positions {
		details.Positions = append(details.Positions, position)
	}
	slices.SortFunc(details.Positions, func(a, b domain.ValuationPosition) int {
		return compareAssetIDs(a.AssetID, b.AssetID)
	})
	allocation, err := calculateAllocation(portfolioID, positions)
	if err == nil {
		details.Allocation = &allocation
	} else if !errors.Is(err, ErrAllocationUnavailable) {
		return PortfolioDetails{}, err
	}
	return details, nil
}

type PortfolioSummary struct {
	ID            uuid.UUID
	Name          string
	TotalValueEUR *float64
}

func (p *Portfolio) List(ctx context.Context) ([]PortfolioSummary, error) {
	portfolios, err := p.repository.List(ctx)
	if err != nil {
		return nil, err
	}

	summaries := make([]PortfolioSummary, 0, len(portfolios))
	for _, portfolio := range portfolios {
		positions, err := p.valuationPositions.LoadValuationPositions(ctx, portfolio.ID(), nil)
		if err != nil {
			return nil, err
		}
		summary := PortfolioSummary{ID: portfolio.ID(), Name: portfolio.Name()}
		allocation, err := calculateAllocation(portfolio.ID(), positions)
		if err == nil {
			summary.TotalValueEUR = &allocation.TotalValueEUR
		} else if !errors.Is(err, ErrAllocationUnavailable) {
			return nil, err
		}
		summaries = append(summaries, summary)
	}
	return summaries, nil
}

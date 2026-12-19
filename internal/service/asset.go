package service

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/google/uuid"
	"github.com/gorkagg10/equity-calculator-api/internal/domain"
)

type Asset struct {
	assetRepository     domain.AssetRepository
	assetDataRepository domain.AssetDataRepository
}

func NewAsset(
	assetRepository domain.AssetRepository,
	assetDataRepository domain.AssetDataRepository) *Asset {
	return &Asset{
		assetRepository:     assetRepository,
		assetDataRepository: assetDataRepository,
	}
}

func (a *Asset) Add(ctx context.Context, symbol string) (*domain.Asset, error) {
	assetData, err := a.assetDataRepository.GetAssetData(ctx, symbol)
	if err != nil {
		return nil, err
	}
	asset, err := domain.NewAsset(
		uuid.New(),
		assetData,
		time.Now().UTC(),
		time.Now().UTC(),
	)
	if err = a.assetRepository.Add(ctx, asset); err != nil {
		return nil, err
	}
	return asset, nil
}

func (a *Asset) UpdatePrices(ctx context.Context) error {
	assets, err := a.assetRepository.List(ctx)
	if err != nil {
		return fmt.Errorf("listing assets: %w", err)
	}
	var failures []error
	for _, asset := range assets {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := a.updatePrice(ctx, asset); err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", asset.Symbol(), err))
		}
	}
	return errors.Join(failures...)
}

func (a *Asset) updatePrice(ctx context.Context, asset *domain.Asset) error {
	quote, err := a.assetDataRepository.GetAssetData(ctx, asset.Symbol())
	if err != nil {
		return err
	}
	price := quote.Price()
	if price <= 0 || math.IsNaN(price) || math.IsInf(price, 0) {
		return fmt.Errorf("invalid price %v", price)
	}
	if quote.Currency() != asset.Currency() {
		return fmt.Errorf("quote currency %q differs from stored currency %q", quote.Currency(), asset.Currency())
	}
	return a.assetRepository.UpdatePrice(ctx, asset.ID(), price, time.Now().UTC())
}

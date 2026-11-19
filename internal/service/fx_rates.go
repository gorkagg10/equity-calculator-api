package service

import (
	"context"
	"fmt"

	"github.com/gorkagg10/equity-calculator-api/internal/domain"
)

type FxRate struct {
	fxRateRepository    domain.FxRateRepository
	assetDataRepository domain.AssetDataRepository
}

func NewFxRate(
	fxRateRepository domain.FxRateRepository,
	assetDataRepository domain.AssetDataRepository,
) *FxRate {
	return &FxRate{
		fxRateRepository:    fxRateRepository,
		assetDataRepository: assetDataRepository,
	}
}

func (fx *FxRate) RefreshUSDToEUR(ctx context.Context) error {
	return fx.RefreshRate(ctx, "USD", "EUR=X")
}

func (fx *FxRate) RefreshRate(ctx context.Context, currency, symbol string) error {
	assetData, err := fx.assetDataRepository.GetAssetData(ctx, symbol)
	if err != nil {
		return err
	}

	rate := assetData.Price()
	if !finiteNonnegative(rate) || rate == 0 {
		return fmt.Errorf("invalid rate to EUR for %s: %v", currency, rate)
	}
	fxRate := domain.NewFxRate(currency, symbol, rate)

	return fx.fxRateRepository.Upsert(ctx, fxRate)
}

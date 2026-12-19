package postgres_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gorkagg10/equity-calculator-api/internal/domain"
	"github.com/gorkagg10/equity-calculator-api/internal/repository/postgres"
	"github.com/gorkagg10/equity-calculator-api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestAssetRepository_FindByID(t *testing.T) {
	assetID := uuid.New()
	timeNow := time.Now().UTC().Truncate(time.Microsecond)

	exampleAsset, err := domain.NewAsset(
		assetID,
		domain.NewAssetData(
			"TST",
			"test",
			10.00,
			"EUR",
			"ESP",
		),
		timeNow,
		timeNow,
	)
	require.NoError(t, err)

	tests := []struct {
		name    string // description of this test case
		before  func(t *testing.T, assetRepository *postgres.AssetRepository)
		assetID uuid.UUID
		want    *domain.Asset
		wantErr bool
	}{
		{
			name:    "asset not found",
			assetID: assetID,
			wantErr: true,
		},
		{
			name: "success finding asset by ID",
			before: func(t *testing.T, assetRepository *postgres.AssetRepository) {
				require.NoError(t, assetRepository.Add(t.Context(), exampleAsset))
			},
			assetID: assetID,
			want:    exampleAsset,
		},
	}
	for _, tt := range tests {
		db := startDatabase(t)
		require.NotNil(t, db)
		require.NoError(t, postgres.Migrate(db, "app-test", "migrations"))

		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			a := postgres.NewAssetRepository(db)
			if tt.before != nil {
				tt.before(t, a)
			}
			got, err := a.FindByID(t.Context(), tt.assetID)
			if err != nil && !tt.wantErr {
				t.Errorf("FindByID() failed: %v", err)
				return
			}
			require.Equal(t, tt.want, got)
		})
	}
}

type assetQuotes func(context.Context, string) (*domain.AssetData, error)

func (quotes assetQuotes) GetAssetData(ctx context.Context, symbol string) (*domain.AssetData, error) {
	return quotes(ctx, symbol)
}

func TestAssetPriceRefresh(t *testing.T) {
	db := startDatabase(t)
	require.NoError(t, postgres.Migrate(db, "app-test", "migrations"))
	repository := postgres.NewAssetRepository(db)
	previousUpdate := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)

	failedID := uuid.MustParse("00000000-0000-4000-8000-000000000001")
	updatedID := uuid.MustParse("00000000-0000-4000-8000-000000000002")
	for id, symbol := range map[uuid.UUID]string{failedID: "FAIL", updatedID: "OK"} {
		asset, err := domain.NewAsset(id, domain.NewAssetData(symbol, "Stored name", 10, "EUR", "TEST"), previousUpdate, previousUpdate)
		require.NoError(t, err)
		require.NoError(t, repository.Add(t.Context(), asset))
	}

	quoteFailure := errors.New("quote unavailable")
	quotes := assetQuotes(func(_ context.Context, symbol string) (*domain.AssetData, error) {
		if symbol == "FAIL" {
			return nil, quoteFailure
		}
		return domain.NewAssetData(symbol, "Provider name", 12.3456, "EUR", "OTHER"), nil
	})

	assetService := service.NewAsset(repository, quotes)
	require.ErrorIs(t, assetService.UpdatePrices(t.Context()), quoteFailure)
	failed, err := repository.FindByID(t.Context(), failedID)
	require.NoError(t, err)
	require.Equal(t, 10.0, failed.Price())
	require.True(t, failed.UpdatedAt().Equal(previousUpdate))

	updated, err := repository.FindByID(t.Context(), updatedID)
	require.NoError(t, err)
	require.Equal(t, 12.3456, updated.Price())
	require.True(t, updated.UpdatedAt().After(previousUpdate))
	require.Equal(t, "Stored name", updated.Name())
	require.Equal(t, "TEST", updated.Exchange())
}

func TestUSDToEURRefresh(t *testing.T) {
	db := startDatabase(t)
	require.NoError(t, postgres.Migrate(db, "app-test", "migrations"))
	ctx := t.Context()

	var rate float64
	var quoteErr error
	quotes := assetQuotes(func(_ context.Context, symbol string) (*domain.AssetData, error) {
		require.Equal(t, "EUR=X", symbol)
		if quoteErr != nil {
			return nil, quoteErr
		}
		return domain.NewAssetData(symbol, "", rate, "EUR", ""), nil
	})
	fx := service.NewFxRate(postgres.NewFxRateRepository(db), quotes)
	readRate := func() float64 {
		t.Helper()
		var saved float64
		require.NoError(t, db.QueryRowContext(ctx, "SELECT rate_to_eur FROM fx_rates WHERE currency = 'USD'").Scan(&saved))
		return saved
	}

	rate = 0.8
	require.NoError(t, fx.RefreshUSDToEUR(ctx))
	require.Equal(t, 0.8, readRate())
	rate = 0.9
	require.NoError(t, fx.RefreshUSDToEUR(ctx))
	require.Equal(t, 0.9, readRate())
	rate = 0
	require.Error(t, fx.RefreshUSDToEUR(ctx))
	require.Equal(t, 0.9, readRate())
	quoteErr = errors.New("quote unavailable")
	require.ErrorIs(t, fx.RefreshUSDToEUR(ctx), quoteErr)
	require.Equal(t, 0.9, readRate())
}

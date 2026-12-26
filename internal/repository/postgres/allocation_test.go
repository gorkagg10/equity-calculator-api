package postgres_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/gorkagg10/equity-calculator-api/internal/domain"
	portfoliodto "github.com/gorkagg10/equity-calculator-api/internal/http/dto/portfolio"
	"github.com/gorkagg10/equity-calculator-api/internal/http/handler"
	"github.com/gorkagg10/equity-calculator-api/internal/repository/postgres"
	"github.com/gorkagg10/equity-calculator-api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestPortfolioAllocation(t *testing.T) {
	db := startDatabase(t)
	require.NoError(t, postgres.Migrate(db, "app-test", "migrations"))
	portfolios := postgres.NewPortfolioRepository(db)
	positions := postgres.NewPositionRepository(db)
	assets := postgres.NewAssetRepository(db)
	rates := postgres.NewFxRateRepository(db)
	router := chi.NewRouter()
	router.Mount("/v1/portfolios", handler.NewPortfolio(service.NewPortfolio(portfolios, positions)).Routes())
	get := func(path string, status int) *httptest.ResponseRecorder {
		t.Helper()
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/v1/portfolios/"+path, nil))
		require.Equal(t, status, response.Code, response.Body.String())
		return response
	}

	getAllocation := func(id string, status int) *httptest.ResponseRecorder {
		return get(id+"/allocation", status)
	}

	require.JSONEq(t, `[]`, get("", http.StatusOK).Body.String())

	now := time.Now().UTC()
	emptyPortfolio, err := domain.NewPortfolio(uuid.New(), "vacío", now, now)
	require.NoError(t, err)
	require.NoError(t, portfolios.AddPortfolio(t.Context(), emptyPortfolio))
	portfolio, err := domain.NewPortfolio(uuid.New(), "test", now, now)
	require.NoError(t, err)
	require.NoError(t, portfolios.AddPortfolio(t.Context(), portfolio))
	portfolioID := portfolio.ID().String()

	getAllocation("invalid", http.StatusBadRequest)
	getAllocation(uuid.NewString(), http.StatusNotFound)
	get("invalid", http.StatusBadRequest)
	get(uuid.NewString(), http.StatusNotFound)

	empty := getAllocation(portfolioID, http.StatusOK)
	var allocation service.PortfolioAllocation
	require.NoError(t, json.Unmarshal(empty.Body.Bytes(), &allocation))
	require.Equal(t, portfolio.ID(), allocation.PortfolioID)
	require.Zero(t, allocation.TotalValueEUR)
	require.Equal(t, []service.AssetAllocation{}, allocation.Assets)

	readDetails := func() portfoliodto.GetPortfolioResponse {
		t.Helper()
		response := get(portfolioID, http.StatusOK)
		var details portfoliodto.GetPortfolioResponse
		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &details))
		require.Equal(t, portfolio.ID(), details.ID)
		require.Equal(t, portfolio.Name(), details.Name)
		require.WithinDuration(t, now, details.CreatedAt, time.Microsecond)
		require.WithinDuration(t, now, details.UpdatedAt, time.Microsecond)
		return details
	}
	emptyDetails := readDetails()
	require.Equal(t, []portfoliodto.PortfolioAsset{}, emptyDetails.Assets)
	require.NotNil(t, emptyDetails.TotalValueEUR)
	require.Zero(t, *emptyDetails.TotalValueEUR)

	eurAssetID, usdAssetID := uuid.New(), uuid.New()
	eurPositionID, usdPositionID := uuid.New(), uuid.New()
	for _, entry := range []struct {
		assetID, positionID uuid.UUID
		symbol, currency    string
		price, quantity     float64
	}{
		{eurAssetID, eurPositionID, "EURTEST", "EUR", 10, 6},
		{usdAssetID, usdPositionID, "USDTEST", "USD", 25, 2},
	} {
		asset, err := domain.NewAsset(entry.assetID, domain.NewAssetData(entry.symbol, "test", entry.price, entry.currency, "TEST"), now, now)
		require.NoError(t, err)
		require.NoError(t, assets.Add(t.Context(), asset))
		position := domain.NewPosition(entry.positionID, portfolio.ID(), entry.assetID, entry.quantity, entry.currency, now, now)
		require.NoError(t, positions.Upsert(t.Context(), position))
	}

	getAllocation(portfolioID, http.StatusUnprocessableEntity)
	unvaluedDetails := readDetails()
	require.Nil(t, unvaluedDetails.TotalValueEUR)
	require.Len(t, unvaluedDetails.Assets, 2)
	require.JSONEq(t, fmt.Sprintf(`[
		{"id":"%s","name":"test","total_value_eur":null},
		{"id":"%s","name":"vacío","total_value_eur":0}
	]`, portfolio.ID(), emptyPortfolio.ID()), get("", http.StatusOK).Body.String())
	require.NoError(t, rates.Upsert(t.Context(), domain.NewFxRate("USD", "EUR=X", 0.8)))
	response := getAllocation(portfolioID, http.StatusOK)
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &allocation))
	require.Equal(t, 100.0, allocation.TotalValueEUR)
	require.JSONEq(t, fmt.Sprintf(`[
		{"id":"%s","name":"test","total_value_eur":100},
		{"id":"%s","name":"vacío","total_value_eur":0}
	]`, portfolio.ID(), emptyPortfolio.ID()), get("", http.StatusOK).Body.String())
	require.ElementsMatch(t, []service.AssetAllocation{
		{AssetID: eurAssetID, PositionID: eurPositionID, ValueEUR: 60, Percentage: 60},
		{AssetID: usdAssetID, PositionID: usdPositionID, ValueEUR: 40, Percentage: 40},
	}, allocation.Assets)

	details := readDetails()
	require.NotNil(t, details.TotalValueEUR)
	require.Equal(t, 100.0, *details.TotalValueEUR)
	require.Len(t, details.Assets, 2)
	detailsByAsset := make(map[uuid.UUID]portfoliodto.PortfolioAsset)
	for _, asset := range details.Assets {
		detailsByAsset[asset.AssetID] = asset
	}
	usd := detailsByAsset[usdAssetID]
	require.Equal(t, "USDTEST", usd.Symbol)
	require.Equal(t, "test", usd.Name)
	require.Equal(t, "TEST", usd.Exchange)
	require.Equal(t, "USD", usd.Currency)
	require.Equal(t, 25.0, usd.Price)
	require.Equal(t, usdPositionID, usd.Position.ID)
	require.Equal(t, 2.0, usd.Position.Quantity)
	require.Equal(t, "USD", usd.Position.Currency)
	require.WithinDuration(t, now, usd.UpdatedAt, time.Microsecond)
	require.WithinDuration(t, now, usd.Position.CreatedAt, time.Microsecond)
	require.NotNil(t, usd.ValueEUR)
	require.NotNil(t, usd.Percentage)
	require.Equal(t, 40.0, *usd.ValueEUR)
	require.Equal(t, 40.0, *usd.Percentage)

	// Rebalance still loads only the requested positions.
	selected, err := positions.LoadValuationPositions(t.Context(), portfolio.ID(), []uuid.UUID{usdPositionID})
	require.NoError(t, err)
	require.Contains(t, selected, usdPositionID)
	require.Len(t, selected, 1)
}

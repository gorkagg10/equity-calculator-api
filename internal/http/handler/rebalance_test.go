package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/gorkagg10/equity-calculator-api/internal/domain"
	"github.com/gorkagg10/equity-calculator-api/internal/service"
	"github.com/stretchr/testify/require"
)

type valuationPositionsStub struct {
	portfolioID uuid.UUID
	positions   map[uuid.UUID]domain.ValuationPosition
}

func (s valuationPositionsStub) LoadValuationPositions(_ context.Context, portfolioID uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]domain.ValuationPosition, error) {
	positions := make(map[uuid.UUID]domain.ValuationPosition)
	if portfolioID == s.portfolioID {
		for _, id := range ids {
			if position, ok := s.positions[id]; ok {
				positions[id] = position
			}
		}
	}
	return positions, nil
}

func TestRebalancePortfolio(t *testing.T) {
	portfolioID, eurID, usdID, usdAssetID := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	positions := valuationPositionsStub{portfolioID: portfolioID, positions: map[uuid.UUID]domain.ValuationPosition{
		eurID: {ID: eurID, Symbol: "EURTEST", Name: "Euro Asset", Quantity: 10, Price: 10, Currency: "EUR", RateToEUR: 1},
		usdID: {ID: usdID, AssetID: usdAssetID, Symbol: "USDTEST", Name: "US Asset", Quantity: 2, Price: 25, Currency: "USD", RateToEUR: 0.8},
	}}
	router := chi.NewRouter()
	router.Mount("/v1/portfolios", NewPortfolio(service.NewPortfolio(nil, positions)).Routes())
	path := "/v1/portfolios/" + portfolioID.String() + "/rebalance"
	payload := fmt.Sprintf(`{"targets":[{"position_id":%q,"percentage":50},{"position_id":%q,"percentage":50}]}`, eurID, usdID)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, path, strings.NewReader(payload)))

	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	var response struct {
		Purchases []service.RebalancePurchase `json:"purchases"`
	}
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &response))
	require.Len(t, response.Purchases, 2)
	require.Zero(t, response.Purchases[0].Quantity)
	require.Equal(t, "EURTEST", response.Purchases[0].Ticker)
	require.Equal(t, "Euro Asset", response.Purchases[0].Name)
	require.Equal(t, service.RebalancePurchase{
		PositionID: usdID, AssetID: usdAssetID, Ticker: "USDTEST", Name: "US Asset", Quantity: 3, Amount: 75, Currency: "USD",
	}, response.Purchases[1])

	for _, tc := range []struct {
		name      string
		budget    float64
		eurAmount float64
		usdAmount float64
	}{
		{"below exact rebalance", 30, 0, 37.5},
		{"exact rebalance", 60, 0, 75},
		{"above exact rebalance", 100, 20, 100},
		{"zero budget", 0, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := fmt.Sprintf(`{"investment_amount_eur":%g,"targets":[{"position_id":%q,"percentage":50},{"position_id":%q,"percentage":50}]}`, tc.budget, eurID, usdID)
			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, path, strings.NewReader(body)))
			require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())

			var response struct {
				Purchases []service.RebalancePurchase `json:"purchases"`
			}
			require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &response))
			require.Len(t, response.Purchases, 2)
			require.InDelta(t, tc.eurAmount, response.Purchases[0].Amount, 1e-9)
			require.InDelta(t, tc.eurAmount/10, response.Purchases[0].Quantity, 1e-9)
			require.InDelta(t, tc.usdAmount, response.Purchases[1].Amount, 1e-9)
			require.InDelta(t, tc.usdAmount/25, response.Purchases[1].Quantity, 1e-9)
			require.InDelta(t, tc.budget, response.Purchases[0].Amount+0.8*response.Purchases[1].Amount, 1e-9)
		})
	}

	for _, tc := range []struct {
		name   string
		body   string
		status int
	}{
		{"negative budget", fmt.Sprintf(`{"investment_amount_eur":-1,"targets":[{"position_id":%q,"percentage":100}]}`, eurID), http.StatusBadRequest},
		{"incomplete sum", fmt.Sprintf(`{"targets":[{"position_id":%q,"percentage":90}]}`, eurID), http.StatusBadRequest},
		{"position outside portfolio", fmt.Sprintf(`{"targets":[{"position_id":%q,"percentage":100}]}`, uuid.New()), http.StatusNotFound},
		{"requires selling", fmt.Sprintf(`{"targets":[{"position_id":%q,"percentage":0},{"position_id":%q,"percentage":100}]}`, eurID, usdID), http.StatusUnprocessableEntity},
	} {
		t.Run(tc.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, path, strings.NewReader(tc.body)))
			require.Equal(t, tc.status, recorder.Code, recorder.Body.String())
		})
	}
}

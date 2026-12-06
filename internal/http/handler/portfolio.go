package handler

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/gorkagg10/equity-calculator-api/internal/domain"
	portfoliodto "github.com/gorkagg10/equity-calculator-api/internal/http/dto/portfolio"
	"github.com/gorkagg10/equity-calculator-api/internal/service"
)

type Portfolio struct {
	service *service.Portfolio
}

func NewPortfolio(service *service.Portfolio) *Portfolio {
	return &Portfolio{
		service: service,
	}
}

func (p *Portfolio) Routes() *chi.Mux {
	router := chi.NewRouter()
	router.Post("/", p.Add)
	router.Get("/", p.List)
	router.Get("/{portfolioID}", p.Get)
	router.Post("/{portfolioID}/rebalance", p.Rebalance)
	router.Get("/{portfolioID}/allocation", p.Allocation)

	return router
}

func (p *Portfolio) List(w http.ResponseWriter, r *http.Request) {
	portfolios, err := p.service.List(r.Context())
	if err != nil {
		handleServiceError(w, err)
		return
	}

	response := make([]portfoliodto.ListPortfolioItem, 0, len(portfolios))
	for _, portfolio := range portfolios {
		response = append(response, portfoliodto.ListPortfolioItem{
			ID:            portfolio.ID,
			Name:          portfolio.Name,
			TotalValueEUR: portfolio.TotalValueEUR,
		})
	}
	writeJSON(w, http.StatusOK, response)
}

func (p *Portfolio) Add(w http.ResponseWriter, r *http.Request) {
	var requestBody portfoliodto.AddPortfolioRequest
	if err := json.NewDecoder(r.Body).Decode(&requestBody); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_BODY", "malformed JSON body")
		return
	}
	if err := requestBody.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_BODY", err.Error())
		return
	}

	portfolio, err := p.service.AddPortfolio(r.Context(), requestBody.Name)
	if err != nil {
		handleServiceError(w, err)
		return
	}
	response := portfoliodto.AddPortfolioResponse{
		ID: portfolio.ID().String(),
	}
	writeJSON(w, http.StatusCreated, response)
}

func handleServiceError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, domain.ErrInvalidName):
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
	default:
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "unexpected error")
	}
}

func (p *Portfolio) Rebalance(w http.ResponseWriter, r *http.Request) {
	portfolioID, err := uuid.Parse(chi.URLParam(r, "portfolioID"))
	if err != nil || portfolioID == uuid.Nil {
		writeError(w, http.StatusBadRequest, "INVALID_PORTFOLIO_ID", "invalid portfolio ID")
		return
	}

	var request service.RebalanceRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_BODY", "malformed JSON body")
		return
	}

	purchases, err := p.service.Rebalance(r.Context(), portfolioID, request)
	switch {
	case errors.Is(err, service.ErrInvalidRebalance):
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
	case errors.Is(err, domain.ErrPositionNotFound):
		writeError(w, http.StatusNotFound, "POSITION_NOT_FOUND", err.Error())
	case errors.Is(err, service.ErrRebalanceUnavailable):
		writeError(w, http.StatusUnprocessableEntity, "REBALANCE_UNAVAILABLE", err.Error())
	case err != nil:
		handleServiceError(w, err)
	default:
		writeJSON(w, http.StatusOK, struct {
			Purchases []service.RebalancePurchase `json:"purchases"`
		}{Purchases: purchases})
	}
}

func (p *Portfolio) Allocation(w http.ResponseWriter, r *http.Request) {
	portfolioID, err := uuid.Parse(chi.URLParam(r, "portfolioID"))
	if err != nil || portfolioID == uuid.Nil {
		writeError(w, http.StatusBadRequest, "INVALID_PORTFOLIO_ID", "invalid portfolio ID")
		return
	}

	allocation, err := p.service.Allocation(r.Context(), portfolioID)
	switch {
	case errors.Is(err, domain.ErrPortfolioNotFound):
		writeError(w, http.StatusNotFound, "PORTFOLIO_NOT_FOUND", err.Error())
	case errors.Is(err, service.ErrAllocationUnavailable):
		writeError(w, http.StatusUnprocessableEntity, "ALLOCATION_UNAVAILABLE", err.Error())
	case err != nil:
		handleServiceError(w, err)
	default:
		writeJSON(w, http.StatusOK, allocation)
	}
}

func (p *Portfolio) Get(w http.ResponseWriter, r *http.Request) {
	portfolioID, err := uuid.Parse(chi.URLParam(r, "portfolioID"))
	if err != nil || portfolioID == uuid.Nil {
		writeError(w, http.StatusBadRequest, "INVALID_PORTFOLIO_ID", "invalid portfolio ID")
		return
	}
	details, err := p.service.Get(r.Context(), portfolioID)
	switch {
	case errors.Is(err, domain.ErrPortfolioNotFound):
		writeError(w, http.StatusNotFound, "PORTFOLIO_NOT_FOUND", err.Error())
		return
	case err != nil:
		handleServiceError(w, err)
		return
	}

	portfolio := details.Portfolio
	response := portfoliodto.GetPortfolioResponse{
		ID: portfolio.ID(), Name: portfolio.Name(),
		CreatedAt: portfolio.CreatedAt(), UpdatedAt: portfolio.UpdatedAt(),
		Assets: make([]portfoliodto.PortfolioAsset, 0, len(details.Positions)),
	}
	allocations := make(map[uuid.UUID]service.AssetAllocation)
	if details.Allocation != nil {
		response.TotalValueEUR = &details.Allocation.TotalValueEUR
		for _, allocation := range details.Allocation.Assets {
			allocations[allocation.PositionID] = allocation
		}
	}
	for _, position := range details.Positions {
		asset := portfoliodto.PortfolioAsset{
			AssetID: position.AssetID, Name: position.Name,
			Symbol: position.Symbol, Exchange: position.Exchange,
			Price: position.Price, Currency: position.Currency,
			CreatedAt: position.AssetCreatedAt, UpdatedAt: position.AssetUpdatedAt,
			Position: portfoliodto.PortfolioPosition{
				ID: position.ID, Quantity: position.Quantity, Currency: position.PositionCurrency,
				CreatedAt: position.PositionCreatedAt, UpdatedAt: position.PositionUpdatedAt,
			},
		}
		if allocation, ok := allocations[position.ID]; ok {
			asset.ValueEUR = &allocation.ValueEUR
			asset.Percentage = &allocation.Percentage
		}
		response.Assets = append(response.Assets, asset)
	}
	writeJSON(w, http.StatusOK, response)
}

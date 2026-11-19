package portfolio

import (
	"time"

	"github.com/google/uuid"
)

type GetPortfolioResponse struct {
	ID            uuid.UUID        `json:"id"`
	Name          string           `json:"name"`
	CreatedAt     time.Time        `json:"created_at"`
	UpdatedAt     time.Time        `json:"updated_at"`
	TotalValueEUR *float64         `json:"total_value_eur"`
	Assets        []PortfolioAsset `json:"assets"`
}

type PortfolioAsset struct {
	AssetID    uuid.UUID         `json:"asset_id"`
	Name       string            `json:"name"`
	Symbol     string            `json:"symbol"`
	Exchange   string            `json:"exchange"`
	Price      float64           `json:"price"`
	Currency   string            `json:"currency"`
	CreatedAt  time.Time         `json:"created_at"`
	UpdatedAt  time.Time         `json:"updated_at"`
	Position   PortfolioPosition `json:"position"`
	ValueEUR   *float64          `json:"value_eur"`
	Percentage *float64          `json:"percentage"`
}

type PortfolioPosition struct {
	ID        uuid.UUID `json:"id"`
	Quantity  float64   `json:"quantity"`
	Currency  string    `json:"currency"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

package portfolio

import "github.com/google/uuid"

type ListPortfolioItem struct {
	ID            uuid.UUID `json:"id"`
	Name          string    `json:"name"`
	TotalValueEUR *float64  `json:"total_value_eur"`
}

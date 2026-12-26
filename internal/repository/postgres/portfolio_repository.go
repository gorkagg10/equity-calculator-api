package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"

	"github.com/google/uuid"

	"github.com/gorkagg10/equity-calculator-api/internal/domain"
)

func lockPortfolio(ctx context.Context, db dbExecutor, portfolioID uuid.UUID) error {
	var id uuid.UUID
	// Serialize position writers without blocking unrelated foreign-key checks.
	err := db.QueryRowContext(ctx, `SELECT id FROM portfolios WHERE id = $1 FOR NO KEY UPDATE`, portfolioID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ErrPortfolioNotFound
	}
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil && !errors.Is(err, ctxErr) {
			// lib/pq can return only PostgreSQL's cancellation error.
			err = errors.Join(err, ctxErr)
		}
		return fmt.Errorf("locking portfolio for transaction registration: %w", err)
	}
	return nil
}

type PortfolioRepository struct {
	pgClient *sql.DB
}

func NewPortfolioRepository(pgClient *sql.DB) *PortfolioRepository {
	return &PortfolioRepository{
		pgClient: pgClient,
	}
}

func (p PortfolioRepository) AddPortfolio(ctx context.Context, portfolio *domain.Portfolio) error {
	if err := p.pgClient.QueryRowContext(
		ctx,
		`INSERT INTO portfolios (id, name, created_at, updated_at)
				VALUES($1, $2, $3, $4);`, portfolio.ID(), portfolio.Name(), portfolio.CreatedAt(), portfolio.UpdatedAt()).Err(); err != nil {
		slog.ErrorContext(ctx, "inserting portfolio in database", slog.String("error", err.Error()))
		return err
	}
	return nil
}

func (p PortfolioRepository) FindByID(ctx context.Context, portfolioID uuid.UUID) (*domain.Portfolio, error) {
	var portfolio Portfolio

	if err := p.pgClient.QueryRowContext(
		ctx,
		`SELECT id, name, created_at, updated_at
		 FROM portfolios
		 WHERE id = $1
		`, portfolioID).Scan(&portfolio.ID, &portfolio.Name, &portfolio.CreatedAt, &portfolio.UpdatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domain.ErrPortfolioNotFound
		}
		return nil, err
	}

	domainPortfolio, err := domain.NewPortfolio(
		portfolio.ID,
		portfolio.Name,
		portfolio.CreatedAt,
		portfolio.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}

	return domainPortfolio, nil
}

func (p PortfolioRepository) List(ctx context.Context) ([]*domain.Portfolio, error) {
	rows, err := p.pgClient.QueryContext(ctx, `
		SELECT id, name, created_at, updated_at
		FROM portfolios
		ORDER BY name, id
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	portfolios := make([]*domain.Portfolio, 0)
	for rows.Next() {
		var row Portfolio
		if err := rows.Scan(&row.ID, &row.Name, &row.CreatedAt, &row.UpdatedAt); err != nil {
			return nil, err
		}
		portfolio, err := domain.NewPortfolio(row.ID, row.Name, row.CreatedAt, row.UpdatedAt)
		if err != nil {
			return nil, err
		}
		portfolios = append(portfolios, portfolio)
	}
	return portfolios, rows.Err()
}

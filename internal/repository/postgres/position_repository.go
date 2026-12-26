package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"

	"github.com/gorkagg10/equity-calculator-api/internal/domain"
	"github.com/gorkagg10/equity-calculator-api/internal/service"
)

type PositionRepository struct {
	pgClient *sql.DB
}

func NewPositionRepository(pgClient *sql.DB) *PositionRepository {
	return &PositionRepository{
		pgClient: pgClient,
	}
}

func (p PositionRepository) Upsert(ctx context.Context, position *domain.Position) error {
	if err := p.pgClient.QueryRowContext(
		ctx,
		`INSERT INTO positions (id, portfolio_id, asset_id, quantity, currency, created_at, updated_at)
			VALUES($1, $2, $3, $4, $5, $6, $7)
		 ON CONFLICT (portfolio_id, asset_id)
		 DO UPDATE SET
		 	quantity = EXCLUDED.quantity,
			updated_at = EXCLUDED.updated_at;
		`,
		position.ID(), position.PortfolioID(), position.AssetID(), position.Quantity(), position.Currency(), position.CreatedAt(), position.UpdatedAt(),
	).Err(); err != nil {
		return err
	}
	return nil
}

func (p PositionRepository) LoadPosition(ctx context.Context, portfolioID, assetID uuid.UUID) (*domain.Position, error) {
	var position Position

	if err := p.pgClient.QueryRowContext(
		ctx,
		`SELECT id, portfolio_id, asset_id, quantity, currency, created_at, updated_at
		 FROM positions
		 WHERE portfolio_id = $1 AND asset_id = $2
		`, portfolioID, assetID).
		Scan(&position.ID, &position.PortfolioID, &position.AssetID, &position.Quantity, &position.Currency, &position.CreatedAt, &position.UpdatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domain.ErrPositionNotFound
		}
		return nil, err
	}

	return domain.NewPosition(
		position.ID,
		position.PortfolioID,
		position.AssetID,
		position.Quantity,
		position.Currency,
		position.CreatedAt,
		position.UpdatedAt,
	), nil
}

func (p PositionRepository) LoadValuationPositions(ctx context.Context, portfolioID uuid.UUID, positionIDs []uuid.UUID) (map[uuid.UUID]domain.ValuationPosition, error) {
	rows, err := p.pgClient.QueryContext(ctx, `
		SELECT p.id, a.id, p.quantity, a.price, a.currency,
		       CASE WHEN a.currency = 'EUR' THEN 1 ELSE COALESCE(fx.rate_to_eur, 0) END,
		       a.name, a.symbol, a.exchange, a.created_at, a.updated_at,
		       p.currency, p.created_at, p.updated_at
		FROM positions p
		JOIN assets a ON a.id = p.asset_id
		LEFT JOIN fx_rates fx ON fx.currency = a.currency
		WHERE p.portfolio_id = $1 AND ($2::uuid[] IS NULL OR p.id = ANY($2::uuid[]))
	`, portfolioID, pq.Array(positionIDs))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	positions := make(map[uuid.UUID]domain.ValuationPosition, len(positionIDs))
	for rows.Next() {
		var position domain.ValuationPosition
		if err := rows.Scan(
			&position.ID, &position.AssetID, &position.Quantity, &position.Price, &position.Currency, &position.RateToEUR,
			&position.Name, &position.Symbol, &position.Exchange, &position.AssetCreatedAt, &position.AssetUpdatedAt,
			&position.PositionCurrency, &position.PositionCreatedAt, &position.PositionUpdatedAt,
		); err != nil {
			return nil, err
		}
		positions[position.ID] = position
	}
	return positions, rows.Err()
}

func loadRegistrationPositions(ctx context.Context, db dbExecutor, portfolioID uuid.UUID, assetIDs []uuid.UUID) (map[uuid.UUID]domain.Quantity, error) {
	balances := make(map[uuid.UUID]domain.Quantity, len(assetIDs))
	if len(assetIDs) == 0 {
		return balances, nil
	}
	rows, err := db.QueryContext(ctx, `
		SELECT asset_id, quantity::text FROM positions
		WHERE portfolio_id = $1 AND asset_id = ANY($2::uuid[])`, portfolioID, pq.Array(assetIDs))
	if err != nil {
		return nil, fmt.Errorf("loading registration position balances: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var assetID uuid.UUID
		var text string
		if err := rows.Scan(&assetID, &text); err != nil {
			return nil, fmt.Errorf("scanning registration position balance: %w", err)
		}
		quantity, err := domain.ParseQuantity(text)
		if err != nil {
			return nil, fmt.Errorf("parsing position balance for asset %s: %w", assetID, err)
		}
		balances[assetID] = quantity
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading registration position balances: %w", err)
	}
	return balances, nil
}

func upsertRegistrationPositions(
	ctx context.Context, db dbExecutor, portfolioID uuid.UUID, at time.Time, positions []service.RegistrationPosition,
) error {
	if len(positions) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, len(positions))
	assets := make([]uuid.UUID, len(positions))
	quantities := make([]string, len(positions))
	currencies := make([]string, len(positions))
	for i, position := range positions {
		ids[i], assets[i] = position.ID, position.AssetID
		quantities[i], currencies[i] = position.Quantity.String(), position.Currency
	}
	_, err := db.ExecContext(ctx, `
		INSERT INTO positions (id, portfolio_id, asset_id, quantity, currency, created_at, updated_at)
		SELECT p.id, $1, p.asset_id, p.quantity, p.currency, $2, $2
		FROM unnest($3::uuid[], $4::uuid[], $5::numeric[], $6::text[]) AS p(id, asset_id, quantity, currency)
		ON CONFLICT (portfolio_id, asset_id) DO UPDATE
		SET quantity = EXCLUDED.quantity, updated_at = EXCLUDED.updated_at`,
		portfolioID, at, pq.Array(ids), pq.Array(assets), pq.Array(quantities), pq.Array(currencies))
	if err != nil {
		return fmt.Errorf("upserting registration positions: %w", err)
	}
	return nil
}

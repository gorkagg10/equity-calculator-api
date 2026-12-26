package postgres

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/gorkagg10/equity-calculator-api/internal/domain"
)

type AssetRepository struct {
	pgClient *sql.DB
}

func NewAssetRepository(pgClient *sql.DB) *AssetRepository {
	return &AssetRepository{
		pgClient: pgClient,
	}
}

func (a *AssetRepository) Add(ctx context.Context, domainAsset *domain.Asset) error {
	asset := NewAsset(
		domainAsset.ID(),
		domainAsset.Name(),
		domainAsset.Symbol(),
		domainAsset.Currency(),
		domainAsset.Exchange(),
		domainAsset.Price(),
		domainAsset.CreatedAt(),
		domainAsset.UpdatedAt(),
	)

	if err := a.pgClient.QueryRowContext(
		ctx,
		`INSERT INTO assets (id, name, symbol, currency, exchange, price, created_at, updated_at)
				VALUES($1, $2, $3, $4, $5, $6, $7, $8);`,
		asset.ID,
		asset.Name,
		asset.Symbol,
		asset.Currency,
		asset.ExchangeName,
		asset.Price,
		asset.CreatedAt,
		asset.UpdatedAt,
	).Err(); err != nil {
		slog.ErrorContext(ctx, "inserting asset in database", slog.String("error", err.Error()))
		return err
	}
	return nil
}

func (a *AssetRepository) FindByID(ctx context.Context, assetID uuid.UUID) (*domain.Asset, error) {
	var asset Asset

	if err := a.pgClient.QueryRowContext(
		ctx,
		`SELECT id, name, symbol, currency, exchange, price, created_at, updated_at
		 FROM assets
		 WHERE id = $1
		`, assetID).Scan(&asset.ID, &asset.Name, &asset.Symbol, &asset.Currency, &asset.ExchangeName, &asset.Price, &asset.CreatedAt, &asset.UpdatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domain.ErrAssetNotFound
		}
		return nil, err
	}

	return asset.toDomain()
}

func (asset Asset) toDomain() (*domain.Asset, error) {
	return domain.NewAsset(
		asset.ID,
		domain.NewAssetData(
			asset.Symbol,
			asset.Name,
			asset.Price,
			asset.Currency,
			asset.ExchangeName,
		),
		asset.CreatedAt,
		asset.UpdatedAt,
	)
}

func (a *AssetRepository) List(ctx context.Context) ([]*domain.Asset, error) {
	rows, err := a.pgClient.QueryContext(ctx, `
		SELECT id, name, symbol, currency, exchange, price, created_at, updated_at
		FROM assets
		ORDER BY id
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var assets []*domain.Asset
	for rows.Next() {
		var asset Asset
		if err := rows.Scan(&asset.ID, &asset.Name, &asset.Symbol, &asset.Currency, &asset.ExchangeName, &asset.Price, &asset.CreatedAt, &asset.UpdatedAt); err != nil {
			return nil, err
		}
		domainAsset, err := asset.toDomain()
		if err != nil {
			return nil, err
		}
		assets = append(assets, domainAsset)
	}
	return assets, rows.Err()
}

func (a *AssetRepository) UpdatePrice(ctx context.Context, assetID uuid.UUID, price float64, updatedAt time.Time) error {
	result, err := a.pgClient.ExecContext(ctx, `
		UPDATE assets
		SET price = $2, updated_at = $3
		WHERE id = $1
	`, assetID, price, updatedAt)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count == 0 {
		return domain.ErrAssetNotFound
	}
	return nil
}

package persistence

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/townseed/townseed/services/land/internal/domain"
)

func (t transaction) SaveFacility(ctx context.Context, parcel domain.ParcelID, kind string, removed bool, version int64) error {
	_, err := t.tx.Exec(ctx, `INSERT INTO facilities (parcel_id, kind, removed, version) VALUES ($1, $2, $3, $4)
		ON CONFLICT (parcel_id, kind) DO UPDATE SET removed = excluded.removed, version = excluded.version
		WHERE facilities.version < excluded.version`, parcel, kind, removed, version)
	return err
}

func (t transaction) SaveLandscape(ctx context.Context, stage, version int64) error {
	_, err := t.tx.Exec(ctx, "UPDATE landscape SET stage = $1, version = $2 WHERE version < $2", stage, version)
	return err
}

func (t transaction) HasUnpricedParcel(ctx context.Context) (exists bool, err error) {
	err = t.tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM parcels p WHERE terrain = 'plain'
		AND NOT EXISTS (SELECT 1 FROM reference_prices WHERE parcel_id = p.id))`).Scan(&exists)
	return exists, err
}

func (t transaction) ListPlaces(ctx context.Context) (places []domain.Place, stage int64, err error) {
	if err := t.tx.QueryRow(ctx, "SELECT stage FROM landscape").Scan(&stage); err != nil {
		return nil, 0, err
	}
	rows, err := t.tx.Query(ctx, `SELECT id::text, x, y, terrain,
		(SELECT count(*) FROM facilities WHERE parcel_id = p.id AND kind <> 'house' AND NOT removed),
		(SELECT count(*) FROM facilities WHERE parcel_id = p.id AND kind = 'house' AND NOT removed),
		EXISTS (SELECT 1 FROM reference_prices WHERE parcel_id = p.id)
		FROM parcels p ORDER BY y, x`)
	if err != nil {
		return nil, 0, err
	}
	places, err = pgx.CollectRows(rows, pgx.RowToStructByPos[domain.Place])
	return places, stage, err
}

func (t transaction) SaveReferencePrices(ctx context.Context, prices []domain.ReferencePrice) error {
	parcels, values := make([]string, len(prices)), make([]int64, len(prices))
	for i, p := range prices {
		parcels[i], values[i] = string(p.Parcel), int64(p.Price)
	}
	_, err := t.tx.Exec(ctx, `INSERT INTO reference_prices (parcel_id, price) SELECT * FROM unnest($1::uuid[], $2::bigint[])
		ON CONFLICT (parcel_id) DO UPDATE SET price = excluded.price`, parcels, values)
	return err
}

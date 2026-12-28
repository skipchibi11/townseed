package persistence

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/townseed/townseed/services/land/internal/domain"
)

const parcelColumns = "id, x, y, terrain, starter, coalesce(owner_id, ''), coalesce(land_use, ''), version, coalesce(asking_price, 0)"

func scanParcel(row pgx.CollectableRow) (p domain.Parcel, err error) {
	err = row.Scan(&p.ID, &p.X, &p.Y, &p.Terrain, &p.Starter, &p.Owner, &p.Use, &p.Version, &p.AskingPrice)
	return p, err
}

func (s *Store) ListParcels(ctx context.Context) ([]domain.Parcel, error) {
	rows, err := s.pool.Query(ctx, "SELECT "+parcelColumns+`,
		EXISTS (SELECT 1 FROM parcel_purchases WHERE parcel_id = parcels.id AND status IN ('preparing', 'pending')),
		coalesce((SELECT price FROM reference_prices WHERE parcel_id = parcels.id), 0),
		coalesce((SELECT price FROM parcel_purchases WHERE parcel_id = parcels.id AND status IN ('paying', 'completed') ORDER BY id DESC LIMIT 1), 0)
		FROM parcels ORDER BY y, x`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (p domain.Parcel, err error) {
		err = row.Scan(&p.ID, &p.X, &p.Y, &p.Terrain, &p.Starter, &p.Owner, &p.Use, &p.Version, &p.AskingPrice, &p.InPurchase, &p.ReferencePrice, &p.LastSalePrice)
		return p, err
	})
}

func (t transaction) HasStarterGrant(ctx context.Context, player domain.PlayerID) (exists bool, err error) {
	err = t.tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM starter_grants WHERE player_id = $1)", player).Scan(&exists)
	return exists, err
}

func (t transaction) LockFreeStarterParcel(ctx context.Context) (domain.Parcel, error) {
	// 川沿いの中央から順に埋め、街が一か所から広がるようにする
	rows, err := t.tx.Query(ctx, "SELECT "+parcelColumns+` FROM parcels
		WHERE starter AND owner_id IS NULL
		ORDER BY (7 - x) + abs(y - 8), y, x
		LIMIT 1 FOR UPDATE SKIP LOCKED`)
	if err != nil {
		return domain.Parcel{}, err
	}
	parcel, err := pgx.CollectExactlyOneRow(rows, scanParcel)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Parcel{}, domain.ErrNoParcelsLeft
	}
	return parcel, err
}

func (t transaction) SaveStarterGrant(ctx context.Context, parcel domain.Parcel) error {
	if err := t.SaveParcel(ctx, parcel); err != nil {
		return err
	}
	_, err := t.tx.Exec(ctx, "INSERT INTO starter_grants (player_id, parcel_id) VALUES ($1, $2)", parcel.Owner, parcel.ID)
	return err
}

func (t transaction) SaveParcel(ctx context.Context, parcel domain.Parcel) error {
	_, err := t.tx.Exec(ctx, `UPDATE parcels SET owner_id = nullif($2, ''), land_use = nullif($3, ''), version = $4, asking_price = nullif($5::bigint, 0)
		WHERE id = $1`, parcel.ID, parcel.Owner, parcel.Use, parcel.Version, parcel.AskingPrice)
	return err
}

func (t transaction) LockParcel(ctx context.Context, id domain.ParcelID) (domain.Parcel, error) {
	rows, err := t.tx.Query(ctx, "SELECT "+parcelColumns+" FROM parcels WHERE id = $1 FOR UPDATE", id)
	if err != nil {
		return domain.Parcel{}, err
	}
	parcel, err := pgx.CollectExactlyOneRow(rows, scanParcel)
	if errors.Is(err, pgx.ErrNoRows) {
		return parcel, domain.ErrParcelNotFound
	}
	if err != nil {
		return parcel, err
	}
	// ロックを待つ間に変わった可能性があるため、ロックした後に読む
	err = t.tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM parcel_purchases WHERE parcel_id = $1 AND status IN ('preparing', 'pending'))", id).Scan(&parcel.InPurchase)
	return parcel, err
}

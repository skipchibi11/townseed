package persistence

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/townseed/townseed/services/land/internal/domain"
)

func (t transaction) LockTown(ctx context.Context) (town domain.Town, err error) {
	err = t.tx.QueryRow(ctx, "SELECT expansions, priced_date FROM town FOR UPDATE").Scan(&town.Expansions, &town.PricedDate)
	return town, err
}

func (t transaction) CountUnowned(ctx context.Context) (starters, forSale int, err error) {
	err = t.tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE starter), count(*) FILTER (WHERE NOT starter)
		FROM parcels WHERE owner_id IS NULL AND terrain = 'plain'`).Scan(&starters, &forSale)
	return starters, forSale, err
}

func (t transaction) SaveTown(ctx context.Context, town domain.Town) error {
	_, err := t.tx.Exec(ctx, "UPDATE town SET expansions = $1, priced_date = $2", town.Expansions, town.PricedDate)
	return err
}

func (t transaction) AddParcels(ctx context.Context, parcels []domain.Parcel) error {
	_, err := t.tx.CopyFrom(ctx, pgx.Identifier{"parcels"}, []string{"x", "y", "terrain", "starter"},
		pgx.CopyFromSlice(len(parcels), func(i int) ([]any, error) {
			p := parcels[i]
			return []any{p.X, p.Y, string(p.Terrain), p.Starter}, nil
		}))
	return err
}

func (t transaction) CountHoldings(ctx context.Context, player domain.PlayerID) (n int, err error) {
	// 別の区画を同時に申し込んでも、1つずつ数えられるようにする
	if _, err := t.tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtext('holdings'), hashtext($1))", player); err != nil {
		return 0, err
	}
	err = t.tx.QueryRow(ctx, `SELECT (SELECT count(*) FROM parcels WHERE owner_id = $1 AND NOT starter)
		+ (SELECT count(*) FROM parcel_purchases WHERE buyer_id = $1 AND status IN ('preparing', 'pending'))`, player).Scan(&n)
	return n, err
}

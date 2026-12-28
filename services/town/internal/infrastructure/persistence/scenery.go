package persistence

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/townseed/townseed/services/town/internal/application"
)

// 保存は、保存済みの版より新しい通知だけを使う。重複した通知や、遅れて届いた古い通知では何も変わらない。

func (s *Store) SaveField(ctx context.Context, f application.Field) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO fields (parcel_id, crop, started_at, matures_at, removed, version) VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (parcel_id) DO UPDATE SET crop = excluded.crop, started_at = excluded.started_at, matures_at = excluded.matures_at,
			removed = excluded.removed, version = excluded.version
		WHERE fields.version < excluded.version`, f.Parcel, f.Crop, f.StartedAt, f.MaturesAt, f.Removed, f.Version)
	return err
}

func (s *Store) SaveWorkshop(ctx context.Context, w application.Workshop) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO workshops (parcel_id, working, removed, version) VALUES ($1, $2, $3, $4)
		ON CONFLICT (parcel_id) DO UPDATE SET working = excluded.working, removed = excluded.removed, version = excluded.version
		WHERE workshops.version < excluded.version`, w.Parcel, w.Working, w.Removed, w.Version)
	return err
}

func (s *Store) SaveShop(ctx context.Context, shop application.Shop) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO shops (parcel_id, stocked, visits, removed, version) VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (parcel_id) DO UPDATE SET stocked = excluded.stocked, visits = excluded.visits,
			removed = excluded.removed, version = excluded.version
		WHERE shops.version < excluded.version`, shop.Parcel, shop.Stocked, shop.Visits, shop.Removed, shop.Version)
	return err
}

func (s *Store) SaveHouse(ctx context.Context, h application.House) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO houses (parcel_id, completed, removed, version) VALUES ($1, $2, $3, $4)
		ON CONFLICT (parcel_id) DO UPDATE SET completed = excluded.completed, removed = excluded.removed, version = excluded.version
		WHERE houses.version < excluded.version`, h.Parcel, h.Completed, h.Removed, h.Version)
	return err
}

func (s *Store) SavePopulation(ctx context.Context, p application.Population, event application.Event) error {
	return s.inTx(ctx, func(t transaction) error {
		tag, err := t.tx.Exec(ctx, `INSERT INTO population (population, version) VALUES ($1, $2)
		ON CONFLICT (single) DO UPDATE SET population = excluded.population, version = excluded.version
		WHERE population.version < excluded.version`, p.Population, p.Version)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		return t.AppendEvent(ctx, event)
	})
}

func (s *Store) Scenery(ctx context.Context) (scenery application.Scenery, err error) {
	if err = s.pool.QueryRow(ctx, "SELECT coalesce(max(population), 0) FROM population").Scan(&scenery.Population); err != nil {
		return scenery, err
	}
	if scenery.Fields, err = list[application.Field](ctx, s, "SELECT parcel_id::text, crop, started_at, matures_at, removed, version FROM fields WHERE NOT removed ORDER BY parcel_id"); err != nil {
		return scenery, err
	}
	if scenery.Workshops, err = list[application.Workshop](ctx, s, "SELECT parcel_id::text, working, removed, version FROM workshops WHERE NOT removed ORDER BY parcel_id"); err != nil {
		return scenery, err
	}
	if scenery.Shops, err = list[application.Shop](ctx, s, "SELECT parcel_id::text, stocked, visits, removed, version FROM shops WHERE NOT removed ORDER BY parcel_id"); err != nil {
		return scenery, err
	}
	scenery.Houses, err = list[application.House](ctx, s, "SELECT parcel_id::text, completed, removed, version FROM houses WHERE NOT removed ORDER BY parcel_id")
	return scenery, err
}

func list[T any](ctx context.Context, s *Store, query string) ([]T, error) {
	rows, err := s.pool.Query(ctx, query)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[T])
}

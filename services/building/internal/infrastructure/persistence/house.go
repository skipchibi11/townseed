package persistence

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/townseed/townseed/services/building/internal/application"
	"github.com/townseed/townseed/services/building/internal/domain"
)

const (
	houseColumns = "h.id::text, h.parcel_id::text, p.owner_id, h.price, h.status, h.cancel_reason, h.paid, h.started_at, h.completes_at"
	fromHouses   = " FROM houses h JOIN parcels p ON p.id = h.parcel_id "
	selectHouse  = "SELECT " + houseColumns + fromHouses
)

func many[T any](rows pgx.Rows, err error) ([]T, error) {
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[T])
}

// one は1行を返す。なければnotFoundを返す。
func one[T any](notFound error) func(pgx.Rows, error) (T, error) {
	return func(rows pgx.Rows, err error) (T, error) {
		if err != nil {
			var zero T
			return zero, err
		}
		value, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[T])
		if errors.Is(err, pgx.ErrNoRows) {
			err = notFound
		}
		return value, err
	}
}

var (
	oneParcel  = one[domain.Parcel](domain.ErrParcelNotFound)
	oneHouse   = one[domain.House](domain.ErrHouseNotFound)
	onePayment = one[domain.Payment](application.ErrPaymentNotFound)
)

func (s *Store) ListHouses(ctx context.Context, player domain.PlayerID) ([]application.HouseState, error) {
	// IDは受け付けた順に大きくなる。前の所有者が取り消された建築は含めない
	rows, err := s.pool.Query(ctx, "SELECT DISTINCT ON (h.parcel_id) "+houseColumns+`,
		EXISTS (SELECT 1 FROM rent_payments WHERE house_id = h.id AND date = (SELECT max(date) FROM rents))`+fromHouses+`
		WHERE p.owner_id = $1 AND h.status <> 'removed' AND (h.status <> 'cancelled' OR h.player_id = $1)
		ORDER BY h.parcel_id, h.id DESC`, player)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (state application.HouseState, err error) {
		h := &state.House
		err = row.Scan(&h.ID, &h.Parcel, &h.Owner, &h.Price, &h.Status, &h.CancelReason, &h.Paid, &h.StartedAt, &h.CompletesAt, &state.Occupied)
		return state, err
	})
}

func (t transaction) SaveParcel(ctx context.Context, p domain.Parcel) (bool, error) {
	tag, err := t.tx.Exec(ctx, `INSERT INTO parcels (id, owner_id, residential, transfer_id, version) VALUES ($1, $2, $3, nullif($4, '')::uuid, $5)
		ON CONFLICT (id) DO UPDATE SET owner_id = excluded.owner_id, residential = excluded.residential,
			transfer_id = excluded.transfer_id, version = excluded.version
		WHERE parcels.version < excluded.version`, p.ID, p.Owner, p.Residential, p.Transfer, p.Version)
	return tag.RowsAffected() == 1, err
}

func (t transaction) LockParcel(ctx context.Context, id domain.ParcelID) (domain.Parcel, error) {
	return oneParcel(t.tx.Query(ctx, "SELECT id::text, owner_id, residential, coalesce(transfer_id::text, ''), version FROM parcels WHERE id = $1 FOR UPDATE", id))
}

func (t transaction) IsParcelInUse(ctx context.Context, id domain.ParcelID) (inUse bool, err error) {
	err = t.tx.QueryRow(ctx, "SELECT status <> 'completed' OR NOT paid FROM houses WHERE parcel_id = $1 AND status NOT IN ('cancelled', 'removed') FOR UPDATE", id).Scan(&inUse)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return inUse, err
}

func (t transaction) SaveReferencePrices(ctx context.Context, date int64, prices map[domain.ParcelID]domain.Money) error {
	parcels, values := make([]string, 0, len(prices)), make([]int64, 0, len(prices))
	for parcel, price := range prices {
		parcels, values = append(parcels, string(parcel)), append(values, int64(price))
	}
	// 同時に届いても待ち合わないよう、常に区画の順で保存する
	_, err := t.tx.Exec(ctx, `INSERT INTO reference_prices (parcel_id, price, date)
		SELECT p.parcel_id, p.price, $3 FROM unnest($1::uuid[], $2::bigint[]) AS p (parcel_id, price) ORDER BY 1
		ON CONFLICT (parcel_id) DO UPDATE SET price = excluded.price, date = excluded.date
		WHERE reference_prices.date <= excluded.date`, parcels, values, date)
	return err
}

func (t transaction) HasHouse(ctx context.Context, parcel domain.ParcelID) (exists bool, err error) {
	err = t.tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM houses WHERE parcel_id = $1 AND status NOT IN ('cancelled', 'removed'))", parcel).Scan(&exists)
	return exists, err
}

func (t transaction) RemoveHouse(ctx context.Context, parcel domain.ParcelID) (id domain.HouseID, err error) {
	err = t.tx.QueryRow(ctx, "UPDATE houses SET status = 'removed' WHERE parcel_id = $1 AND status NOT IN ('cancelled', 'removed') RETURNING id::text", parcel).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		err = domain.ErrHouseNotFound
	}
	return id, err
}

func (t transaction) FindHouseByKey(ctx context.Context, player domain.PlayerID, key string) (domain.House, error) {
	return oneHouse(t.tx.Query(ctx, selectHouse+"WHERE h.player_id = $1 AND h.idempotency_key = $2", player, key))
}

func (t transaction) LockHouse(ctx context.Context, id domain.HouseID) (domain.House, error) {
	return oneHouse(t.tx.Query(ctx, selectHouse+"WHERE h.id = $1 FOR UPDATE OF h", id))
}

func (t transaction) LockDueHouses(ctx context.Context, now domain.GameTime, limit int) ([]domain.House, error) {
	return many[domain.House](t.tx.Query(ctx, selectHouse+`WHERE h.status = 'building' AND h.completes_at <= $1
		ORDER BY h.completes_at LIMIT $2 FOR UPDATE OF h SKIP LOCKED`, now, limit))
}

func (t transaction) LockStalledHouses(ctx context.Context, before time.Time, limit int) ([]domain.House, error) {
	return many[domain.House](t.tx.Query(ctx, selectHouse+`WHERE NOT h.paid AND h.status <> 'cancelled' AND h.requested_at <= $1
		ORDER BY h.requested_at LIMIT $2 FOR UPDATE OF h SKIP LOCKED`, before, limit))
}

func (t transaction) AddHouse(ctx context.Context, h domain.House, key string, requestedAt time.Time) error {
	_, err := t.tx.Exec(ctx, `INSERT INTO houses (id, parcel_id, player_id, idempotency_key, price, status, cancel_reason, paid, started_at, completes_at, requested_at, version)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, (SELECT coalesce(max(version), 0) FROM houses WHERE parcel_id = $2))`,
		h.ID, h.Parcel, h.Owner, key, h.Price, h.Status, h.CancelReason, h.Paid, h.StartedAt, h.CompletesAt, requestedAt)
	return err
}

func (t transaction) SaveHouse(ctx context.Context, h domain.House) error {
	_, err := t.tx.Exec(ctx, "UPDATE houses SET status = $2, cancel_reason = $3, paid = $4, started_at = $5, completes_at = $6 WHERE id = $1",
		h.ID, h.Status, h.CancelReason, h.Paid, h.StartedAt, h.CompletesAt)
	return err
}

func (t transaction) SaveHouseRequest(ctx context.Context, id domain.HouseID, requestedAt time.Time) error {
	_, err := t.tx.Exec(ctx, "UPDATE houses SET requested_at = $2 WHERE id = $1", id, requestedAt)
	return err
}

func (t transaction) RefreshHouseView(ctx context.Context, id domain.HouseID) (application.HouseView, error) {
	view := application.HouseView{House: id}
	// 撤去した住宅では、撤去する前に完成していたかを知らせる必要はない
	err := t.tx.QueryRow(ctx, "UPDATE houses SET version = version + 1 WHERE id = $1 RETURNING parcel_id::text, status = 'completed', status = 'removed', version", id).
		Scan(&view.Parcel, &view.Completed, &view.Removed, &view.Version)
	return view, err
}

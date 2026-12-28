package persistence

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/townseed/townseed/services/population/internal/application"
	"github.com/townseed/townseed/services/population/internal/domain"
)

const (
	selectDays = "SELECT date, population, wanted, bought, hours FROM days "
	countHomes = "SELECT (SELECT count(*) FROM parcels WHERE owned), (SELECT count(*) FROM houses WHERE completed)"
)

func (s *Store) LastDays(ctx context.Context, limit int) ([]domain.Census, error) {
	rows, err := s.pool.Query(ctx, selectDays+"ORDER BY date DESC LIMIT $1", limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[domain.Census])
}

func (s *Store) CountHomes(ctx context.Context) (homes domain.Homes, err error) {
	err = s.pool.QueryRow(ctx, countHomes).Scan(&homes.Parcels, &homes.Houses)
	return homes, err
}

func (t transaction) CountHomes(ctx context.Context) (homes domain.Homes, err error) {
	err = t.tx.QueryRow(ctx, countHomes).Scan(&homes.Parcels, &homes.Houses)
	return homes, err
}

func (t transaction) SaveParcel(ctx context.Context, id domain.ParcelID, owned bool, version int64) error {
	_, err := t.tx.Exec(ctx, `INSERT INTO parcels (id, owned, version) VALUES ($1, $2, $3)
		ON CONFLICT (id) DO UPDATE SET owned = excluded.owned, version = excluded.version WHERE parcels.version < excluded.version`, id, owned, version)
	return err
}

func (t transaction) SaveHouse(ctx context.Context, id domain.ParcelID, completed bool, version int64) error {
	_, err := t.tx.Exec(ctx, `INSERT INTO houses (parcel_id, completed, version) VALUES ($1, $2, $3)
		ON CONFLICT (parcel_id) DO UPDATE SET completed = excluded.completed, version = excluded.version WHERE houses.version < excluded.version`, id, completed, version)
	return err
}

func (t transaction) LockLastDay(ctx context.Context) (domain.Census, bool, error) {
	rows, err := t.tx.Query(ctx, selectDays+"ORDER BY date DESC LIMIT 1 FOR UPDATE")
	if err != nil {
		return domain.Census{}, false, err
	}
	day, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[domain.Census])
	if errors.Is(err, pgx.ErrNoRows) {
		return day, false, nil
	}
	return day, err == nil, err
}

func (t transaction) AddDay(ctx context.Context, day domain.Census, allowanceID string, requestedAt time.Time) (bool, error) {
	tag, err := t.tx.Exec(ctx, `INSERT INTO days (date, population, wanted, bought, allowance_id, requested_at)
		VALUES ($1, $2, $3, $4, $5, $6) ON CONFLICT (date) DO NOTHING`, day.Date, day.Population, day.Wanted, day.Bought, allowanceID, requestedAt)
	return tag.RowsAffected() == 1, err
}

func (t transaction) CompleteAllowance(ctx context.Context, allowanceID string, issued domain.Money) error {
	_, err := t.tx.Exec(ctx, "UPDATE days SET issued = $2 WHERE allowance_id = $1 AND issued IS NULL", allowanceID, issued)
	return err
}

func (t transaction) LockStalledAllowances(ctx context.Context, before time.Time, limit int) (map[string]domain.Census, error) {
	return t.lockStalledDays(ctx, `SELECT allowance_id::text, date, population FROM days
		WHERE issued IS NULL AND requested_at <= $1 ORDER BY requested_at LIMIT $2 FOR UPDATE`, before, limit)
}

func (t transaction) LockStalledRents(ctx context.Context, before time.Time, limit int) (map[string]domain.Census, error) {
	return t.lockStalledDays(ctx, `SELECT rent_id::text, date, population FROM days
		WHERE rent_id IS NOT NULL AND rent_paid IS NULL AND rent_requested_at <= $1 ORDER BY rent_requested_at LIMIT $2 FOR UPDATE`, before, limit)
}

// lockStalledDays は、結果が届いていない日をロックし、依頼のIDとともに返す。
// 1秒ごとに最後の日をロックする処理と重なっても、次の機会まで延びないよう、飛ばさずに待つ。
func (t transaction) lockStalledDays(ctx context.Context, query string, before time.Time, limit int) (map[string]domain.Census, error) {
	rows, err := t.tx.Query(ctx, query, before, limit)
	if err != nil {
		return nil, err
	}
	stalled := map[string]domain.Census{}
	var id string
	var day domain.Census
	_, err = pgx.ForEachRow(rows, []any{&id, &day.Date, &day.Population}, func() error {
		stalled[id] = day
		return nil
	})
	return stalled, err
}

func (t transaction) AddRent(ctx context.Context, date int64, rentID string, requestedAt time.Time) (bool, error) {
	tag, err := t.tx.Exec(ctx, "UPDATE days SET rent_id = $2, rent_requested_at = $3 WHERE date = $1 AND rent_id IS NULL", date, rentID, requestedAt)
	return tag.RowsAffected() == 1, err
}

func (t transaction) CompleteRent(ctx context.Context, rentID string, paid domain.Money) error {
	_, err := t.tx.Exec(ctx, "UPDATE days SET rent_paid = $2 WHERE rent_id = $1 AND rent_paid IS NULL", rentID, paid)
	return err
}

func (t transaction) SaveRentRequest(ctx context.Context, rentID string, requestedAt time.Time) error {
	_, err := t.tx.Exec(ctx, "UPDATE days SET rent_requested_at = $2 WHERE rent_id = $1", rentID, requestedAt)
	return err
}

func (t transaction) SaveAllowanceRequest(ctx context.Context, allowanceID string, requestedAt time.Time) error {
	_, err := t.tx.Exec(ctx, "UPDATE days SET requested_at = $2 WHERE allowance_id = $1", allowanceID, requestedAt)
	return err
}

func (t transaction) IsWaiting(ctx context.Context, date int64) (waiting bool, err error) {
	err = t.tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM days WHERE date = $1 AND (issued IS NULL OR (rent_id IS NOT NULL AND rent_paid IS NULL)))
		OR EXISTS (SELECT 1 FROM purchases WHERE bought IS NULL)`, date).Scan(&waiting)
	return waiting, err
}

func (t transaction) SaveHours(ctx context.Context, day domain.Census) error {
	_, err := t.tx.Exec(ctx, "UPDATE days SET hours = $2 WHERE date = $1", day.Date, day.Hours)
	return err
}

func (t transaction) AddPurchase(ctx context.Context, p application.Purchase, wanted int64, requestedAt time.Time) error {
	_, err := t.tx.Exec(ctx, `INSERT INTO purchases (id, date, from_hour, to_hour, wanted, requested_at) VALUES ($1, $2, $3, $4, $5, $6)`,
		p.ID, p.Date, p.From, p.To, wanted, requestedAt)
	return err
}

func (t transaction) CompletePurchase(ctx context.Context, id string, bought int64) error {
	_, err := t.tx.Exec(ctx, `WITH done AS (UPDATE purchases SET bought = $2 WHERE id = $1 AND bought IS NULL RETURNING date, wanted, bought)
		UPDATE days SET wanted = days.wanted + done.wanted, bought = days.bought + done.bought FROM done WHERE days.date = done.date`, id, bought)
	return err
}

func (t transaction) LockStalledPurchases(ctx context.Context, before time.Time, limit int) ([]application.Purchase, error) {
	rows, err := t.tx.Query(ctx, `SELECT p.id::text, date, population, from_hour, to_hour FROM purchases p JOIN days USING (date)
		WHERE p.bought IS NULL AND p.requested_at <= $1 ORDER BY p.requested_at LIMIT $2 FOR UPDATE OF p SKIP LOCKED`, before, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[application.Purchase])
}

func (t transaction) SavePurchaseRequest(ctx context.Context, id string, requestedAt time.Time) error {
	_, err := t.tx.Exec(ctx, "UPDATE purchases SET requested_at = $2 WHERE id = $1", id, requestedAt)
	return err
}

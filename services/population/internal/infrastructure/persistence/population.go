package persistence

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/townseed/townseed/services/population/internal/domain"
)

const (
	selectDays = "SELECT date, population, wanted, bought FROM days "
	countOwned = "SELECT count(*) FROM owned_parcels"
)

func (s *Store) LastDays(ctx context.Context, limit int) ([]domain.Census, error) {
	rows, err := s.pool.Query(ctx, selectDays+"ORDER BY date DESC LIMIT $1", limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[domain.Census])
}

func (s *Store) CountOwnedParcels(ctx context.Context) (n int64, err error) {
	err = s.pool.QueryRow(ctx, countOwned).Scan(&n)
	return n, err
}

func (t transaction) CountOwnedParcels(ctx context.Context) (n int64, err error) {
	err = t.tx.QueryRow(ctx, countOwned).Scan(&n)
	return n, err
}

func (t transaction) AddOwnedParcel(ctx context.Context, id domain.ParcelID) error {
	_, err := t.tx.Exec(ctx, "INSERT INTO owned_parcels (id) VALUES ($1) ON CONFLICT DO NOTHING", id)
	return err
}

func (t transaction) LastDay(ctx context.Context) (domain.Census, bool, error) {
	rows, err := t.tx.Query(ctx, selectDays+"ORDER BY date DESC LIMIT 1")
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
	rows, err := t.tx.Query(ctx, `SELECT allowance_id::text, date, population, wanted, bought FROM days
		WHERE issued IS NULL AND requested_at <= $1 ORDER BY requested_at LIMIT $2 FOR UPDATE SKIP LOCKED`, before, limit)
	if err != nil {
		return nil, err
	}
	stalled := map[string]domain.Census{}
	var id string
	var day domain.Census
	_, err = pgx.ForEachRow(rows, []any{&id, &day.Date, &day.Population, &day.Wanted, &day.Bought}, func() error {
		stalled[id] = day
		return nil
	})
	return stalled, err
}

func (t transaction) SaveAllowanceRequest(ctx context.Context, allowanceID string, requestedAt time.Time) error {
	_, err := t.tx.Exec(ctx, "UPDATE days SET requested_at = $2 WHERE allowance_id = $1", allowanceID, requestedAt)
	return err
}

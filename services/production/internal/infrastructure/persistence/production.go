package persistence

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/townseed/townseed/services/production/internal/application"
	"github.com/townseed/townseed/services/production/internal/domain"
)

const (
	workshopColumns = "w.id::text, w.parcel_id::text, p.owner_id, w.price, w.status, w.cancel_reason, p.transfer_id IS NOT NULL"
	runColumns      = "id::text, workshop_id::text, player_id, recipe, batches, output, status, reject_reason, started_at, completes_at"
	selectWorkshop  = "SELECT " + workshopColumns + " FROM workshops w JOIN parcels p ON p.id = w.parcel_id "
	selectRun       = "SELECT " + runColumns + " FROM runs "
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
	oneParcel   = one[domain.Parcel](domain.ErrParcelNotFound)
	oneWorkshop = one[domain.Workshop](domain.ErrWorkshopNotFound)
	oneRun      = one[domain.Run](domain.ErrRunNotFound)
)

func (s *Store) ListWorkshops(ctx context.Context, player domain.PlayerID) ([]application.WorkshopState, error) {
	// IDは受け付けた順に大きくなる。前の所有者が取り消された設置は含めない
	workshops, err := many[domain.Workshop](s.pool.Query(ctx, "SELECT DISTINCT ON (w.parcel_id) "+workshopColumns+
		` FROM workshops w JOIN parcels p ON p.id = w.parcel_id
		WHERE p.owner_id = $1 AND w.status <> 'removed' AND (w.status <> 'cancelled' OR w.player_id = $1)
		ORDER BY w.parcel_id, w.id DESC`, player))
	if err != nil {
		return nil, err
	}
	states := make([]application.WorkshopState, len(workshops))
	ids := make([]string, len(workshops))
	for i, workshop := range workshops {
		states[i].Workshop, ids[i] = workshop, string(workshop.ID)
	}
	runs, err := many[domain.Run](s.pool.Query(ctx, "SELECT DISTINCT ON (workshop_id) "+runColumns+
		" FROM runs WHERE workshop_id = ANY($1::uuid[]) AND player_id = $2 ORDER BY workshop_id, id DESC", ids, player))
	if err != nil {
		return nil, err
	}
	for _, run := range runs {
		for i := range states {
			if states[i].Workshop.ID == run.Workshop {
				states[i].Run = &run
			}
		}
	}
	return states, nil
}

func (s *Store) GetRun(ctx context.Context, id domain.RunID) (domain.Run, error) {
	return oneRun(s.pool.Query(ctx, selectRun+"WHERE id = $1", id))
}

func (t transaction) SaveParcel(ctx context.Context, p domain.Parcel) (bool, error) {
	tag, err := t.tx.Exec(ctx, `INSERT INTO parcels (id, owner_id, business, transfer_id, version) VALUES ($1, $2, $3, nullif($4, '')::uuid, $5)
		ON CONFLICT (id) DO UPDATE SET owner_id = excluded.owner_id, business = excluded.business,
			transfer_id = excluded.transfer_id, version = excluded.version
		WHERE parcels.version < excluded.version`, p.ID, p.Owner, p.Business, p.Transfer, p.Version)
	return tag.RowsAffected() == 1, err
}

func (t transaction) LockParcel(ctx context.Context, id domain.ParcelID) (domain.Parcel, error) {
	return oneParcel(t.tx.Query(ctx, "SELECT id::text, owner_id, business, coalesce(transfer_id::text, ''), version FROM parcels WHERE id = $1 FOR UPDATE", id))
}

func (t transaction) IsParcelInUse(ctx context.Context, id domain.ParcelID) (inUse bool, err error) {
	var workshop domain.WorkshopID
	var status domain.WorkshopStatus
	err = t.tx.QueryRow(ctx, "SELECT id::text, status FROM workshops WHERE parcel_id = $1 AND status NOT IN ('cancelled', 'removed') FOR UPDATE", id).
		Scan(&workshop, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil || status != domain.WorkshopReady {
		return true, err
	}
	// ロックを待つ間に変わった可能性があるため、ロックした後に読む
	err = t.tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM runs WHERE workshop_id = $1 AND status IN ('awaiting_materials', 'in_progress', 'storing'))", workshop).Scan(&inUse)
	return inUse, err
}

func (t transaction) RemoveWorkshop(ctx context.Context, parcel domain.ParcelID) (id domain.WorkshopID, err error) {
	err = t.tx.QueryRow(ctx, "UPDATE workshops SET status = 'removed' WHERE parcel_id = $1 AND status NOT IN ('cancelled', 'removed') RETURNING id::text", parcel).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		err = domain.ErrWorkshopNotFound
	}
	return id, err
}

func (t transaction) HasWorkshop(ctx context.Context, parcel domain.ParcelID) (exists bool, err error) {
	err = t.tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM workshops WHERE parcel_id = $1 AND status NOT IN ('cancelled', 'removed'))", parcel).Scan(&exists)
	return exists, err
}

func (t transaction) FindWorkshopByKey(ctx context.Context, player domain.PlayerID, key string) (domain.Workshop, error) {
	return oneWorkshop(t.tx.Query(ctx, selectWorkshop+"WHERE w.player_id = $1 AND w.idempotency_key = $2", player, key))
}

func (t transaction) LockWorkshop(ctx context.Context, id domain.WorkshopID) (domain.Workshop, error) {
	if _, err := t.tx.Exec(ctx, "SELECT 1 FROM workshops WHERE id = $1 FOR UPDATE", id); err != nil {
		return domain.Workshop{}, err
	}
	// ロックを待つ間に変わった可能性があるため、所有者と売買の有無は、ロックした後に読む
	return oneWorkshop(t.tx.Query(ctx, selectWorkshop+"WHERE w.id = $1", id))
}

func (t transaction) LockStalledWorkshops(ctx context.Context, before time.Time, limit int) ([]domain.Workshop, error) {
	return many[domain.Workshop](t.tx.Query(ctx, selectWorkshop+`WHERE w.status IN ('pending', 'paying') AND w.requested_at <= $1
		ORDER BY w.requested_at LIMIT $2 FOR UPDATE OF w SKIP LOCKED`, before, limit))
}

func (t transaction) AddWorkshop(ctx context.Context, w domain.Workshop, key string, requestedAt time.Time) error {
	_, err := t.tx.Exec(ctx, `INSERT INTO workshops (id, parcel_id, player_id, idempotency_key, price, status, cancel_reason, requested_at, version)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, (SELECT coalesce(max(version), 0) FROM workshops WHERE parcel_id = $2))`, w.ID, w.Parcel, w.Owner, key, w.Price, w.Status, w.CancelReason, requestedAt)
	return err
}

func (t transaction) SaveWorkshop(ctx context.Context, w domain.Workshop, requestedAt time.Time) error {
	_, err := t.tx.Exec(ctx, "UPDATE workshops SET status = $2, cancel_reason = $3, requested_at = $4 WHERE id = $1",
		w.ID, w.Status, w.CancelReason, requestedAt)
	return err
}

func (t transaction) IsRunning(ctx context.Context, workshop domain.WorkshopID) (running bool, err error) {
	err = t.tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM runs
		WHERE workshop_id = $1 AND status IN ('awaiting_materials', 'in_progress', 'storing'))`, workshop).Scan(&running)
	return running, err
}

func (t transaction) FindRunByKey(ctx context.Context, player domain.PlayerID, key string) (domain.Run, error) {
	return oneRun(t.tx.Query(ctx, selectRun+"WHERE player_id = $1 AND idempotency_key = $2", player, key))
}

func (t transaction) LockRun(ctx context.Context, id domain.RunID) (domain.Run, error) {
	return oneRun(t.tx.Query(ctx, selectRun+"WHERE id = $1 FOR UPDATE", id))
}

func (t transaction) LockDueRuns(ctx context.Context, now domain.GameTime, limit int) ([]domain.Run, error) {
	return many[domain.Run](t.tx.Query(ctx, selectRun+`WHERE status = 'in_progress' AND completes_at <= $1
		ORDER BY completes_at LIMIT $2 FOR UPDATE SKIP LOCKED`, now, limit))
}

func (t transaction) LockStalledRuns(ctx context.Context, before time.Time, limit int) ([]domain.Run, error) {
	return many[domain.Run](t.tx.Query(ctx, selectRun+`WHERE status IN ('awaiting_materials', 'storing') AND requested_at <= $1
		ORDER BY requested_at LIMIT $2 FOR UPDATE SKIP LOCKED`, before, limit))
}

func (t transaction) AddRun(ctx context.Context, r domain.Run, key string, requestedAt time.Time) error {
	_, err := t.tx.Exec(ctx, `INSERT INTO runs (id, workshop_id, player_id, idempotency_key, recipe, batches, output, status, reject_reason, started_at, completes_at, requested_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)`,
		r.ID, r.Workshop, r.Player, key, r.Recipe, r.Batches, r.Output, r.Status, r.RejectReason, r.StartedAt, r.CompletesAt, requestedAt)
	return err
}

func (t transaction) SaveRun(ctx context.Context, r domain.Run, requestedAt time.Time) error {
	_, err := t.tx.Exec(ctx, `UPDATE runs SET status = $2, reject_reason = $3, started_at = $4, completes_at = $5, requested_at = $6 WHERE id = $1`,
		r.ID, r.Status, r.RejectReason, r.StartedAt, r.CompletesAt, requestedAt)
	return err
}

func (t transaction) RefreshWorkshopView(ctx context.Context, id domain.WorkshopID) (application.WorkshopView, error) {
	view := application.WorkshopView{Workshop: id}
	err := t.tx.QueryRow(ctx, "UPDATE workshops SET version = version + 1 WHERE id = $1 RETURNING parcel_id::text, status = 'removed', version", id).
		Scan(&view.Parcel, &view.Removed, &view.Version)
	if err != nil {
		return view, err
	}
	// ロックを待つ間に変わった可能性があるため、ロックした後に読む
	err = t.tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM runs WHERE workshop_id = $1 AND status IN ('in_progress', 'storing'))", id).Scan(&view.Working)
	return view, err
}

package persistence

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/townseed/townseed/services/farm/internal/domain"
)

const plantingColumns = "id, crop, player_id, status, coalesce(started_at, 0), coalesce(matures_at, 0)"

func (s *Store) ListFields(ctx context.Context, cultivator domain.PlayerID) ([]domain.Field, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT f.id, f.parcel_id, p.cultivator_id, g.id, g.crop, g.player_id, g.status, g.started_at, g.matures_at
		FROM fields f
		JOIN parcels p ON p.id = f.parcel_id
		LEFT JOIN plantings g ON g.field_id = f.id AND g.status IN ('awaiting_seed', 'growing')
		WHERE p.cultivator_id = $1 AND NOT f.removed
		ORDER BY f.id`, cultivator)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.Field, error) {
		var field domain.Field
		var id *domain.PlantingID
		var crop *domain.CropID
		var player *domain.PlayerID
		var status *domain.PlantingStatus
		var started, matures *domain.GameTime
		if err := row.Scan(&field.ID, &field.Parcel, &field.Cultivator, &id, &crop, &player, &status, &started, &matures); err != nil {
			return field, err
		}
		if id != nil {
			field.Current = &domain.Planting{ID: *id, Crop: *crop, Player: *player, Status: *status}
			if started != nil && matures != nil {
				field.Current.StartedAt, field.Current.MaturesAt = *started, *matures
			}
		}
		return field, nil
	})
}

func (t transaction) SaveParcel(ctx context.Context, p domain.Parcel) (bool, error) {
	tag, err := t.tx.Exec(ctx, `INSERT INTO parcels (id, cultivator_id, arable, transfer_id, version) VALUES ($1, $2, $3, nullif($4, '')::uuid, $5)
		ON CONFLICT (id) DO UPDATE SET cultivator_id = excluded.cultivator_id, arable = excluded.arable,
			transfer_id = excluded.transfer_id, version = excluded.version
		WHERE parcels.version < excluded.version`, p.ID, p.Cultivator, p.Arable, p.Transfer, p.Version)
	return tag.RowsAffected() == 1, err
}

func (t transaction) LockParcel(ctx context.Context, id domain.ParcelID) (domain.Parcel, error) {
	p := domain.Parcel{ID: id}
	err := t.tx.QueryRow(ctx, "SELECT cultivator_id, arable, coalesce(transfer_id::text, ''), version FROM parcels WHERE id = $1 FOR UPDATE", id).
		Scan(&p.Cultivator, &p.Arable, &p.Transfer, &p.Version)
	return p, notFoundAs(err, domain.ErrParcelNotFound)
}

func (t transaction) IsPlanted(ctx context.Context, id domain.ParcelID) (bool, error) {
	field, err := t.FindFieldByParcel(ctx, id)
	if errors.Is(err, domain.ErrFieldNotFound) {
		return false, nil
	}
	return field.Current != nil, err
}

func (t transaction) AddField(ctx context.Context, id domain.FieldID, parcel domain.ParcelID) (bool, error) {
	tag, err := t.tx.Exec(ctx, `INSERT INTO fields (id, parcel_id) VALUES ($1, $2)
		ON CONFLICT (parcel_id) DO UPDATE SET removed = false WHERE fields.removed`, id, parcel)
	return tag.RowsAffected() == 1, err
}

func (t transaction) RemoveField(ctx context.Context, parcel domain.ParcelID) (domain.Field, error) {
	field, err := t.FindFieldByParcel(ctx, parcel)
	if err != nil {
		return field, err
	}
	if field.Removed {
		return field, domain.ErrFieldNotFound
	}
	field.Removed = true
	_, err = t.tx.Exec(ctx, "UPDATE fields SET removed = true WHERE id = $1", field.ID)
	return field, err
}

func (t transaction) FindFieldByParcel(ctx context.Context, parcel domain.ParcelID) (domain.Field, error) {
	var id domain.FieldID
	if err := t.tx.QueryRow(ctx, "SELECT id FROM fields WHERE parcel_id = $1", parcel).Scan(&id); err != nil {
		return domain.Field{}, notFoundAs(err, domain.ErrFieldNotFound)
	}
	return t.LockField(ctx, id)
}

func (t transaction) LockField(ctx context.Context, id domain.FieldID) (domain.Field, error) {
	field := domain.Field{ID: id}
	if err := t.tx.QueryRow(ctx, "SELECT parcel_id, removed FROM fields WHERE id = $1 FOR UPDATE", id).Scan(&field.Parcel, &field.Removed); err != nil {
		return field, notFoundAs(err, domain.ErrFieldNotFound)
	}
	// ロックを待つ間に変わった可能性があるため、所有者も栽培も、ロックした後に読む
	if err := t.tx.QueryRow(ctx, "SELECT cultivator_id, transfer_id IS NOT NULL FROM parcels WHERE id = $1", field.Parcel).
		Scan(&field.Cultivator, &field.InTransfer); err != nil {
		return field, err
	}
	planting, err := scanPlanting(t.tx.QueryRow(ctx, "SELECT "+plantingColumns+
		" FROM plantings WHERE field_id = $1 AND status IN ('awaiting_seed', 'growing')", id))
	if errors.Is(err, pgx.ErrNoRows) {
		return field, nil
	}
	field.Current = &planting
	return field, err
}

func (t transaction) NextFieldVersion(ctx context.Context, id domain.FieldID) (version int64, err error) {
	err = t.tx.QueryRow(ctx, "UPDATE fields SET version = version + 1 WHERE id = $1 RETURNING version", id).Scan(&version)
	return version, err
}

func (t transaction) FindPlantingField(ctx context.Context, id domain.PlantingID) (field domain.FieldID, err error) {
	err = t.tx.QueryRow(ctx, "SELECT field_id FROM plantings WHERE id = $1", id).Scan(&field)
	return field, notFoundAs(err, domain.ErrPlantingNotFound)
}

func (t transaction) FindPlanting(ctx context.Context, id domain.PlantingID) (domain.Planting, error) {
	planting, err := scanPlanting(t.tx.QueryRow(ctx, "SELECT "+plantingColumns+" FROM plantings WHERE id = $1", id))
	return planting, notFoundAs(err, domain.ErrPlantingNotFound)
}

func (t transaction) FindPlantingByKey(ctx context.Context, player domain.PlayerID, key string) (*domain.Planting, domain.FieldID, error) {
	var id domain.PlantingID
	var field domain.FieldID
	err := t.tx.QueryRow(ctx, "SELECT id, field_id FROM plantings WHERE player_id = $1 AND idempotency_key = $2", player, key).Scan(&id, &field)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, "", nil
	}
	if err != nil {
		return nil, "", err
	}
	planting, err := t.FindPlanting(ctx, id)
	return &planting, field, err
}

func (t transaction) AddPlanting(ctx context.Context, field domain.FieldID, planting domain.Planting, key string) error {
	_, err := t.tx.Exec(ctx, "INSERT INTO plantings (id, field_id, player_id, idempotency_key, crop, status) VALUES ($1, $2, $3, $4, $5, $6)",
		planting.ID, field, planting.Player, key, planting.Crop, planting.Status)
	return err
}

func (t transaction) SavePlanting(ctx context.Context, planting domain.Planting) error {
	_, err := t.tx.Exec(ctx, "UPDATE plantings SET status = $2, started_at = $3, matures_at = $4 WHERE id = $1",
		planting.ID, planting.Status, planting.StartedAt, planting.MaturesAt)
	return err
}

func scanPlanting(row pgx.Row) (p domain.Planting, err error) {
	err = row.Scan(&p.ID, &p.Crop, &p.Player, &p.Status, &p.StartedAt, &p.MaturesAt)
	return p, err
}

func notFoundAs(err, notFound error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return notFound
	}
	return err
}

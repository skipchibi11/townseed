// Package application はFarmサービスのユースケースを提供する。
package application

import (
	"context"
	"encoding/json"
	"errors"
	"time"
	"uuid"

	"github.com/townseed/townseed/services/farm/internal/domain"
)

// ErrKeyReused は、同じIdempotency-Keyが別の内容で使われたことを表す。
var ErrKeyReused = errors.New("idempotency key was used for another request")

// Clock は現在時刻を返す。
type Clock func() time.Time

type Store interface {
	InTx(ctx context.Context, fn func(Tx) error) error
	ListFields(ctx context.Context, cultivator domain.PlayerID) ([]domain.Field, error)
}

type Tx interface {
	MarkProcessed(ctx context.Context, eventID string) (bool, error)
	// SaveParcel は、保存済みの版より新しい場合だけ区画の複製を更新し、更新したかを返す。
	SaveParcel(ctx context.Context, parcel domain.Parcel) (bool, error)
	// LockParcel は区画をロックして返す。知らない区画ならErrParcelNotFoundを返す。区画は畑より先にロックする。
	LockParcel(ctx context.Context, id domain.ParcelID) (domain.Parcel, error)
	// IsPlanted は、区画の畑をロックし、種の確保待ちか成長中の栽培があるかを返す。
	IsPlanted(ctx context.Context, id domain.ParcelID) (bool, error)
	// AddField は、区画に畑があればfalseを返す。撤去した畑があれば、同じIDと版のまま作り直す。
	AddField(ctx context.Context, id domain.FieldID, parcel domain.ParcelID) (bool, error)
	// RemoveField は、区画の畑を撤去して返す。なければErrFieldNotFoundを返す。
	RemoveField(ctx context.Context, parcel domain.ParcelID) (domain.Field, error)
	FindFieldByParcel(ctx context.Context, parcel domain.ParcelID) (domain.Field, error)
	// LockField は畑をロックして返す。なければErrFieldNotFoundを返す。
	LockField(ctx context.Context, id domain.FieldID) (domain.Field, error)
	// FindPlantingField は栽培がある畑のIDを返す。なければErrPlantingNotFoundを返す。
	FindPlantingField(ctx context.Context, id domain.PlantingID) (domain.FieldID, error)
	FindPlanting(ctx context.Context, id domain.PlantingID) (domain.Planting, error)
	// FindPlantingByKey は、キーが未使用ならnilを返す。
	FindPlantingByKey(ctx context.Context, player domain.PlayerID, key string) (*domain.Planting, domain.FieldID, error)
	AddPlanting(ctx context.Context, field domain.FieldID, planting domain.Planting, key string) error
	SavePlanting(ctx context.Context, planting domain.Planting) error
	// NextFieldVersion は、ロック済みの畑の版を1つ進めて返す。
	NextFieldVersion(ctx context.Context, id domain.FieldID) (int64, error)
	AppendEvent(ctx context.Context, event Event) error
}

type Service struct {
	store    Store
	now      Clock
	calendar domain.Calendar
}

func NewService(store Store, now Clock, calendar domain.Calendar) *Service {
	return &Service{store, now, calendar}
}

// Growth は、作物の成熟までに実際にかかるゲーム内の秒数を返す。
func (s *Service) Growth(crop domain.Crop) domain.GameTime { return s.calendar.Work(crop.Growth()) }

// GameTime は現在のゲーム内時間と、現実の1秒で進む秒数を返す。
func (s *Service) GameTime() (domain.GameTime, int64) {
	return s.calendar.At(s.now()), s.calendar.Rate
}

func (s *Service) ListFields(ctx context.Context, player domain.PlayerID) ([]domain.Field, error) {
	return s.store.ListFields(ctx, player)
}

// CreateField は区画に畑を作る。すでにあれば、その畑とfalseを返す。
func (s *Service) CreateField(ctx context.Context, player domain.PlayerID, parcelID domain.ParcelID) (field domain.Field, created bool, err error) {
	err = s.store.InTx(ctx, func(tx Tx) error {
		parcel, err := tx.LockParcel(ctx, parcelID)
		if err != nil {
			return err
		}
		if err := parcel.CheckField(player); err != nil {
			return err
		}
		if created, err = tx.AddField(ctx, domain.FieldID(uuid.NewV7().String()), parcelID); err != nil {
			return err
		}
		if field, err = tx.FindFieldByParcel(ctx, parcelID); err != nil || !created {
			return err
		}
		return s.announceField(ctx, tx, field)
	})
	return field, created, err
}

type fieldUpdatedData struct {
	FieldID   domain.FieldID   `json:"fieldId"`
	ParcelID  domain.ParcelID  `json:"parcelId"`
	Crop      *domain.CropID   `json:"crop"`
	StartedAt *domain.GameTime `json:"startedAt"`
	MaturesAt *domain.GameTime `json:"maturesAt"`
	Removed   bool             `json:"removed,omitempty"`
	Version   int64            `json:"version"`
}

// removeField は、所有者がいなくなった区画の畑を撤去する。
func (s *Service) removeField(ctx context.Context, tx Tx, parcel domain.ParcelID) error {
	field, err := tx.RemoveField(ctx, parcel)
	if errors.Is(err, domain.ErrFieldNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	return s.announceField(ctx, tx, field)
}

// announceField は、全員の地図に見せる畑の様子を知らせる。畑はロック済みであること。
func (s *Service) announceField(ctx context.Context, tx Tx, field domain.Field) error {
	version, err := tx.NextFieldVersion(ctx, field.ID)
	if err != nil {
		return err
	}
	data := fieldUpdatedData{FieldID: field.ID, ParcelID: field.Parcel, Removed: field.Removed, Version: version}
	if p := field.Current; p != nil && p.Status == domain.Growing {
		data.Crop, data.StartedAt, data.MaturesAt = &p.Crop, &p.StartedAt, &p.MaturesAt
	}
	return tx.AppendEvent(ctx, newEvent(ctx, s.now(), "farm.field_updated.v1", string(field.ID), data))
}

type plantingRequestedData struct {
	PlantingID domain.PlantingID `json:"plantingId"`
	PlayerID   domain.PlayerID   `json:"playerId"`
	Crop       domain.CropID     `json:"crop"`
}

// RequestPlanting は種まきを受け付ける。成長は、Inventoryが種を出庫した後に始まる。
// 同じキーでの再送には、最初に受け付けた栽培を返す。
func (s *Service) RequestPlanting(ctx context.Context, player domain.PlayerID, fieldID domain.FieldID, cropID domain.CropID, key string) (planting domain.Planting, err error) {
	crop, err := domain.FindCrop(cropID)
	if err != nil {
		return planting, err
	}
	err = s.store.InTx(ctx, func(tx Tx) error {
		field, err := tx.LockField(ctx, fieldID)
		if err != nil {
			return err
		}
		existing, existingField, err := tx.FindPlantingByKey(ctx, player, key)
		if err != nil {
			return err
		}
		if existing != nil {
			if existingField != fieldID || existing.Crop != cropID {
				return ErrKeyReused
			}
			planting = *existing
			return nil
		}
		if err := field.RequestPlanting(player, domain.PlantingID(uuid.NewV7().String()), crop); err != nil {
			return err
		}
		planting = *field.Current
		if err := tx.AddPlanting(ctx, field.ID, planting, key); err != nil {
			return err
		}
		return tx.AppendEvent(ctx, newEvent(ctx, s.now(), "farm.planting_requested.v1", string(field.ID),
			plantingRequestedData{planting.ID, player, crop.ID}))
	})
	return planting, err
}

type cropHarvestedData struct {
	PlantingID domain.PlantingID `json:"plantingId"`
	PlayerID   domain.PlayerID   `json:"playerId"`
	Crop       domain.CropID     `json:"crop"`
	Produce    int64             `json:"produce"`
	Seeds      int64             `json:"seeds"`
}

// Harvest は成熟した栽培を収穫する。収穫済みなら、何も変えずに同じ結果を返す。
func (s *Service) Harvest(ctx context.Context, player domain.PlayerID, id domain.PlantingID) (planting domain.Planting, err error) {
	err = s.store.InTx(ctx, func(tx Tx) error {
		fieldID, err := tx.FindPlantingField(ctx, id)
		if err != nil {
			return err
		}
		field, err := tx.LockField(ctx, fieldID)
		if err != nil {
			return err
		}
		if planting, err = tx.FindPlanting(ctx, id); err != nil {
			return err
		}
		if planting.Player != player {
			return domain.ErrNotCultivator
		}
		if planting.Status == domain.Harvested {
			return nil
		}
		if field.Current == nil || field.Current.ID != id {
			return domain.ErrNotMature
		}
		crop, err := field.Harvest(player, s.calendar.At(s.now()))
		if err != nil {
			return err
		}
		planting = *field.Current
		if err := tx.SavePlanting(ctx, planting); err != nil {
			return err
		}
		if err := tx.AppendEvent(ctx, newEvent(ctx, s.now(), "farm.crop_harvested.v1", string(field.ID),
			cropHarvestedData{planting.ID, player, crop.ID, crop.Produce, crop.Seeds})); err != nil {
			return err
		}
		return s.announceField(ctx, tx, field)
	})
	return planting, err
}

type seedResultData struct {
	PlantingID domain.PlantingID `json:"plantingId"`
}

// HandleEvent は他サービスのイベントを処理する。関係のない種類は無視する。
func (s *Service) HandleEvent(ctx context.Context, event InboundEvent) error {
	switch event.Type {
	case "land.parcel_owner_changed.v1":
		return handle(ctx, s, event, func(tx Tx, data parcelOwnerChangedData) error { return s.changeOwner(ctx, tx, data) })
	case "land.transfer_requested.v1":
		return handle(ctx, s, event, func(tx Tx, data transferData) error { return s.holdParcel(ctx, tx, data) })
	case "land.transfer_cancelled.v1":
		return handle(ctx, s, event, func(tx Tx, data transferData) error { return s.releaseParcel(ctx, tx, data) })
	case "inventory.seed_consumed.v1":
		return handle(ctx, s, event, func(tx Tx, data seedResultData) error {
			return s.updatePlanting(ctx, tx, data.PlantingID, func(p *domain.Planting) error {
				return p.ConfirmSeed(s.calendar.At(s.now()), s.calendar)
			})
		})
	case "inventory.seed_rejected.v1":
		return handle(ctx, s, event, func(tx Tx, data seedResultData) error {
			return s.updatePlanting(ctx, tx, data.PlantingID, func(p *domain.Planting) error {
				p.RejectSeed()
				return nil
			})
		})
	}
	return nil
}

// handle は、未処理のイベントだけをfnに渡し、処理済みの記録と結果を同時に確定する。
func handle[T any](ctx context.Context, s *Service, event InboundEvent, fn func(Tx, T) error) error {
	var data T
	if err := json.Unmarshal(event.Data, &data); err != nil {
		return err
	}
	return s.store.InTx(ctx, func(tx Tx) error {
		if first, err := tx.MarkProcessed(ctx, event.ID); err != nil || !first {
			return err
		}
		return fn(tx, data)
	})
}

func (s *Service) updatePlanting(ctx context.Context, tx Tx, id domain.PlantingID, change func(*domain.Planting) error) error {
	fieldID, err := tx.FindPlantingField(ctx, id)
	if err != nil {
		return err
	}
	field, err := tx.LockField(ctx, fieldID)
	if err != nil {
		return err
	}
	planting, err := tx.FindPlanting(ctx, id)
	if err != nil {
		return err
	}
	before := planting.Status
	if err := change(&planting); err != nil {
		return err
	}
	if err := tx.SavePlanting(ctx, planting); err != nil {
		return err
	}
	if before == planting.Status || planting.Status != domain.Growing {
		return nil // 外から見える様子は変わらない
	}
	field.Current = &planting
	return s.announceField(ctx, tx, field)
}

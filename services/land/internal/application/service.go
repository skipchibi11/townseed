// Package application はLandサービスのユースケースを提供する。
package application

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/townseed/townseed/services/land/internal/domain"
)

// Clock は現在時刻を返す。
type Clock func() time.Time

type Store interface {
	InTx(ctx context.Context, fn func(Tx) error) error
	ListParcels(ctx context.Context) ([]domain.Parcel, error)
}

type Tx interface {
	MarkProcessed(ctx context.Context, eventID string) (bool, error)
	HasStarterGrant(ctx context.Context, player domain.PlayerID) (bool, error)
	// LockFreeStarterParcel は、次に付与する区画をロックして返す。なければErrNoParcelsLeftを返す。
	LockFreeStarterParcel(ctx context.Context) (domain.Parcel, error)
	SaveStarterGrant(ctx context.Context, parcel domain.Parcel) error
	AppendEvent(ctx context.Context, event Event) error
}

type Service struct {
	store Store
	now   Clock
}

func NewService(store Store, now Clock) *Service { return &Service{store, now} }

func (s *Service) ListParcels(ctx context.Context) ([]domain.Parcel, error) {
	return s.store.ListParcels(ctx)
}

type registeredData struct {
	PlayerID domain.PlayerID `json:"playerId"`
}

type parcelOwnerChangedData struct {
	ParcelID domain.ParcelID `json:"parcelId"`
	OwnerID  domain.PlayerID `json:"ownerId"`
	Version  int64           `json:"version"`
}

// HandleEvent は他サービスのイベントを処理する。関係のない種類は無視する。
func (s *Service) HandleEvent(ctx context.Context, event InboundEvent) error {
	if event.Type != "player.registered.v1" {
		return nil
	}
	var data registeredData
	if err := json.Unmarshal(event.Data, &data); err != nil {
		return err
	}
	if data.PlayerID == "" {
		return errors.New("playerId is empty")
	}
	return s.store.InTx(ctx, func(tx Tx) error {
		if first, err := tx.MarkProcessed(ctx, event.ID); err != nil || !first {
			return err
		}
		return s.grantStarterParcel(ctx, tx, data.PlayerID)
	})
}

func (s *Service) grantStarterParcel(ctx context.Context, tx Tx, player domain.PlayerID) error {
	if granted, err := tx.HasStarterGrant(ctx, player); err != nil || granted {
		return err
	}
	parcel, err := tx.LockFreeStarterParcel(ctx)
	if err != nil {
		return err
	}
	if err := parcel.GrantTo(player); err != nil {
		return err
	}
	if err := tx.SaveStarterGrant(ctx, parcel); err != nil {
		return err
	}
	return tx.AppendEvent(ctx, newEvent(ctx, s.now(), "land.parcel_owner_changed.v1", string(parcel.ID),
		parcelOwnerChangedData{parcel.ID, parcel.Owner, parcel.Version}))
}

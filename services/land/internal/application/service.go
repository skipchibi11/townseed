// Package application はLandサービスのユースケースを提供する。
package application

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/townseed/townseed/services/land/internal/domain"
)

// Clock は現在時刻を返す。
type Clock func() time.Time

type Store interface {
	InTx(ctx context.Context, fn func(Tx) error) error
	ListParcels(ctx context.Context) ([]domain.Parcel, error)
	// GetPurchase は、なければErrPurchaseNotFoundを返す。
	GetPurchase(ctx context.Context, id domain.PurchaseID) (domain.ParcelPurchase, error)
}

type Tx interface {
	MarkProcessed(ctx context.Context, eventID string) (bool, error)
	HasStarterGrant(ctx context.Context, player domain.PlayerID) (bool, error)
	// LockFreeStarterParcel は、次に付与する区画をロックして返す。なければErrNoParcelsLeftを返す。
	LockFreeStarterParcel(ctx context.Context) (domain.Parcel, error)
	SaveStarterGrant(ctx context.Context, parcel domain.Parcel) error
	// LockParcel は区画をロックして返す。なければErrParcelNotFoundを返す。
	LockParcel(ctx context.Context, id domain.ParcelID) (domain.Parcel, error)
	SaveParcel(ctx context.Context, parcel domain.Parcel) error
	// FindPurchaseByKey は、申し込んだプレイヤーのキーが未使用ならfalseを返す。
	FindPurchaseByKey(ctx context.Context, requester domain.PlayerID, key string) (domain.ParcelPurchase, bool, error)
	// LockPurchase は、なければErrPurchaseNotFoundを返す。
	LockPurchase(ctx context.Context, id domain.PurchaseID) (domain.ParcelPurchase, error)
	// LockStalledPurchases は、最後の依頼がbefore以前で終わっていない購入を古い順に返す。
	LockStalledPurchases(ctx context.Context, before time.Time, limit int) ([]domain.ParcelPurchase, error)
	AddPurchase(ctx context.Context, purchase domain.ParcelPurchase, key string, requestedAt time.Time) error
	// SavePurchase は状態と、最後に依頼した時刻を保存する。
	SavePurchase(ctx context.Context, purchase domain.ParcelPurchase, requestedAt time.Time) error
	// CountHoldings は、購入して持っている区画と、手続き中の購入を合わせた数を返す。
	// 同じプレイヤーの申し込みは、トランザクションが終わるまで待たせる。
	CountHoldings(ctx context.Context, player domain.PlayerID) (int, error)
	// LockTown は、街の広さをロックして返す。
	LockTown(ctx context.Context) (domain.Town, error)
	// CountUnowned は、所有者のいない、初期付与用と販売用の区画の数を返す。
	CountUnowned(ctx context.Context) (starters, forSale int, err error)
	SaveTown(ctx context.Context, town domain.Town) error
	AddParcels(ctx context.Context, parcels []domain.Parcel) error
	// SaveFacility と SaveLandscape は、保存済みの版より新しいときだけ上書きする。
	SaveFacility(ctx context.Context, parcel domain.ParcelID, kind string, removed bool, version int64) error
	SaveLandscape(ctx context.Context, stage, version int64) error
	// HasUnpricedParcel は、参考地価を計算したことのない、川以外の区画があるかを返す。
	HasUnpricedParcel(ctx context.Context) (bool, error)
	// ListPlaces は、すべての区画の場所と、今の景観の段階を返す。
	ListPlaces(ctx context.Context) (places []domain.Place, stage int64, err error)
	SaveReferencePrices(ctx context.Context, prices []domain.ReferencePrice) error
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

func (s *Service) ListParcels(ctx context.Context) ([]domain.Parcel, error) {
	return s.store.ListParcels(ctx)
}

type registeredData struct {
	PlayerID domain.PlayerID `json:"playerId"`
}

type parcelOwnerChangedData struct {
	ParcelID domain.ParcelID `json:"parcelId"`
	// 所有者がいなくなった場合は、OwnerIDとUseがnilになる
	OwnerID *domain.PlayerID `json:"ownerId"`
	Use     *domain.LandUse  `json:"use"`
	Version int64            `json:"version"`
}

// HandleEvent は他サービスのイベントを処理する。関係のない種類は無視する。
func (s *Service) HandleEvent(ctx context.Context, event InboundEvent) error {
	switch event.Type {
	case "player.registered.v1":
		return handle(ctx, s, event, func(tx Tx, data registeredData) error {
			if data.PlayerID == "" {
				return errors.New("playerId is empty")
			}
			return s.grantStarterParcel(ctx, tx, data.PlayerID)
		})
	case "farm.transfer_checked.v1", "production.transfer_checked.v1", "shop.transfer_checked.v1", "building.transfer_checked.v1":
		user, _, _ := strings.Cut(event.Type, ".")
		return handle(ctx, s, event, func(tx Tx, data transferCheckedData) error {
			return s.checkParcel(ctx, tx, domain.User(user), data)
		})
	case "production.workshop_updated.v1", "shop.shop_updated.v1":
		kind := "workshop"
		if event.Type == "shop.shop_updated.v1" {
			kind = "shop"
		}
		return handle(ctx, s, event, func(tx Tx, data facilityUpdatedData) error { return s.saveFacility(ctx, tx, kind, data) })
	case "building.house_updated.v1":
		return handle(ctx, s, event, func(tx Tx, data houseUpdatedData) error { return s.saveHouse(ctx, tx, data) })
	case "town.landscape_updated.v1":
		return handle(ctx, s, event, func(tx Tx, data landscapeUpdatedData) error { return s.saveLandscape(ctx, tx, data) })
	case "wallet.hold_placed.v1":
		return handle(ctx, s, event, func(tx Tx, data holdData) error {
			return s.fundsHeld(ctx, tx, data.HoldID)
		})
	case "wallet.hold_rejected.v1":
		return handle(ctx, s, event, func(tx Tx, data holdRejectedData) error {
			return s.cancelPurchase(ctx, tx, data.HoldID, data.Reason)
		})
	case "wallet.hold_settled.v1":
		return handle(ctx, s, event, func(tx Tx, data holdData) error {
			return s.completePurchase(ctx, tx, data.HoldID)
		})
	case "wallet.payout_completed.v1":
		return handle(ctx, s, event, func(tx Tx, data payoutData) error {
			return s.completePurchase(ctx, tx, data.PayoutID)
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
	return s.announceOwner(ctx, tx, parcel)
}

func (s *Service) announceOwner(ctx context.Context, tx Tx, parcel domain.Parcel) error {
	data := parcelOwnerChangedData{ParcelID: parcel.ID, Version: parcel.Version}
	if parcel.Owner != "" {
		data.OwnerID, data.Use = &parcel.Owner, &parcel.Use
	}
	return tx.AppendEvent(ctx, newEvent(ctx, s.now(), "land.parcel_owner_changed.v1", string(parcel.ID),
		data))
}

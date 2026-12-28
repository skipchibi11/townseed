package application

import (
	"context"
	"errors"

	"github.com/townseed/townseed/services/building/internal/domain"
)

// 区画の所有者の変更と、売買の前に区画を止める処理。3種類の通知は区画の版を共有し、保存済みの版より古い通知は使わない。

type parcelOwnerChangedData struct {
	ParcelID domain.ParcelID `json:"parcelId"`
	// 所有者がいなくなった場合は、OwnerIDとUseがnilになる
	OwnerID *domain.PlayerID `json:"ownerId"`
	Use     *string          `json:"use"`
	Version int64            `json:"version"`
}

type transferData struct {
	PurchaseID string          `json:"purchaseId"`
	ParcelID   domain.ParcelID `json:"parcelId"`
	Version    int64           `json:"version"`
}

type transferCheckedData struct {
	PurchaseID string          `json:"purchaseId"`
	ParcelID   domain.ParcelID `json:"parcelId"`
	InUse      bool            `json:"inUse"`
}

// changeOwner は区画の所有者を保存する。所有者がいなくなれば、住宅を撤去する。
func (s *Service) changeOwner(ctx context.Context, tx Tx, data parcelOwnerChangedData) error {
	parcel := domain.Parcel{ID: data.ParcelID, Version: data.Version}
	parcel.Residential = data.Use != nil && *data.Use == "residential"
	if data.OwnerID != nil {
		if parcel.Owner = *data.OwnerID; parcel.Owner == "" {
			return errors.New("ownerId is empty")
		}
	}
	saved, err := tx.SaveParcel(ctx, parcel)
	if err != nil || !saved || parcel.Owner != "" {
		return err
	}
	return s.removeHouse(ctx, tx, data.ParcelID)
}

// holdParcel は、使われていなければ、売買が終わるまで区画を止める。結果をLandに答える。
func (s *Service) holdParcel(ctx context.Context, tx Tx, data transferData) error {
	parcel, err := tx.LockParcel(ctx, data.ParcelID)
	if err != nil {
		return err
	}
	answer := transferCheckedData{PurchaseID: data.PurchaseID, ParcelID: data.ParcelID}
	if parcel.Transfer != data.PurchaseID {
		if parcel.Version >= data.Version {
			return nil // 終わった売買への、遅れて届いた問い合わせ
		}
		if answer.InUse, err = tx.IsParcelInUse(ctx, data.ParcelID); err != nil {
			return err
		}
		if !answer.InUse {
			parcel.Transfer, parcel.Version = data.PurchaseID, data.Version
			if _, err := tx.SaveParcel(ctx, parcel); err != nil {
				return err
			}
		}
	}
	// 区画の通知と順に届くよう、区画のIDで送る
	return tx.AppendEvent(ctx, newEvent(ctx, s.now(), "building.transfer_checked.v1", string(data.ParcelID), answer))
}

// releaseParcel は、取り消された売買のために止めた区画を、再び使えるようにする。
func (s *Service) releaseParcel(ctx context.Context, tx Tx, data transferData) error {
	parcel, err := tx.LockParcel(ctx, data.ParcelID)
	if err != nil {
		return err
	}
	parcel.Transfer, parcel.Version = "", data.Version
	_, err = tx.SaveParcel(ctx, parcel)
	return err
}

// removeHouse は、所有者がいなくなった区画の住宅を撤去する。
func (s *Service) removeHouse(ctx context.Context, tx Tx, parcel domain.ParcelID) error {
	id, err := tx.RemoveHouse(ctx, parcel)
	if errors.Is(err, domain.ErrHouseNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	return s.announceHouse(ctx, tx, id)
}

type referencePriceData struct {
	ParcelID domain.ParcelID `json:"parcelId"`
	Price    domain.Money    `json:"price"`
}

type referencePricesUpdatedData struct {
	Date   int64                `json:"date"`
	Prices []referencePriceData `json:"prices"`
}

// saveReferencePrices は、人が住む家を選ぶ順に使う参考地価を保存する。
func (s *Service) saveReferencePrices(ctx context.Context, tx Tx, data referencePricesUpdatedData) error {
	prices := make(map[domain.ParcelID]domain.Money, len(data.Prices))
	for _, p := range data.Prices {
		prices[p.ParcelID] = p.Price
	}
	return tx.SaveReferencePrices(ctx, data.Date, prices)
}

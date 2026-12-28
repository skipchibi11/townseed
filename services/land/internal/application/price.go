package application

import (
	"context"
	"errors"

	"github.com/townseed/townseed/services/land/internal/domain"
)

// 参考地価の計算と、そのための設備と景観の複製。複製は、保存済みの版より新しい通知だけを使う。

type facilityUpdatedData struct {
	ParcelID domain.ParcelID `json:"parcelId"`
	Removed  bool            `json:"removed"`
	Version  int64           `json:"version"`
}

type houseUpdatedData struct {
	facilityUpdatedData
	Completed bool `json:"completed"`
}

type landscapeUpdatedData struct {
	Stage   int64 `json:"stage"`
	Version int64 `json:"version"`
}

type referencePriceData struct {
	ParcelID domain.ParcelID `json:"parcelId"`
	Price    domain.Money    `json:"price"`
}

type referencePricesUpdatedData struct {
	Date   int64                `json:"date"`
	Prices []referencePriceData `json:"prices"`
}

func (s *Service) saveFacility(ctx context.Context, tx Tx, kind string, data facilityUpdatedData) error {
	if data.Version < 1 {
		return errors.New("version is invalid")
	}
	return tx.SaveFacility(ctx, data.ParcelID, kind, data.Removed, data.Version)
}

// saveHouse は住宅の様子を保存する。完成するまでは、撤去した設備と同じく数えない。
func (s *Service) saveHouse(ctx context.Context, tx Tx, data houseUpdatedData) error {
	data.Removed = data.Removed || !data.Completed
	return s.saveFacility(ctx, tx, "house", data.facilityUpdatedData)
}

func (s *Service) saveLandscape(ctx context.Context, tx Tx, data landscapeUpdatedData) error {
	if data.Version < 1 || data.Stage < 1 {
		return errors.New("landscape is invalid")
	}
	return tx.SaveLandscape(ctx, data.Stage, data.Version)
}

// UpdateReferencePrices は、ゲーム内の日付が変わっていれば、すべての区画の参考地価を計算して知らせる。
// 変わっていなければ、街が広がって増えた区画の分だけを計算する。止まっていた間の日の分は計算しない。
func (s *Service) UpdateReferencePrices(ctx context.Context) error {
	return s.store.InTx(ctx, func(tx Tx) error {
		town, err := tx.LockTown(ctx)
		if err != nil {
			return err
		}
		today := s.calendar.At(s.now()).Date()
		newDay := today > town.PricedDate
		if !newDay {
			if unpriced, err := tx.HasUnpricedParcel(ctx); err != nil || !unpriced {
				return err
			}
		}
		places, stage, err := tx.ListPlaces(ctx)
		if err != nil {
			return err
		}
		priced := make(map[domain.ParcelID]bool, len(places))
		for _, place := range places {
			priced[place.Parcel] = place.Priced
		}
		var prices []domain.ReferencePrice
		for _, price := range domain.ReferencePrices(places, stage) {
			if newDay || !priced[price.Parcel] {
				prices = append(prices, price)
			}
		}
		if err := tx.SaveReferencePrices(ctx, prices); err != nil {
			return err
		}
		if newDay {
			town.PricedDate = today
			if err := tx.SaveTown(ctx, town); err != nil {
				return err
			}
		}
		data := referencePricesUpdatedData{Date: town.PricedDate, Prices: make([]referencePriceData, len(prices))}
		for i, price := range prices {
			data.Prices[i] = referencePriceData{price.Parcel, price.Price}
		}
		return tx.AppendEvent(ctx, newEvent(ctx, s.now(), "land.reference_prices_updated.v1", "town", data))
	})
}

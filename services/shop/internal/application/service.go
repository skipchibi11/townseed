// Package application はShopサービスのユースケースを提供する。
package application

import (
	"context"
	"errors"
	"time"
	"uuid"

	"github.com/townseed/townseed/services/shop/internal/domain"
)

// ErrKeyReused は、同じIdempotency-Keyが別の内容で使われたことを表す。
var ErrKeyReused = errors.New("idempotency key was used for another request")

const (
	// StalledAfter は、依頼の結果が届かないとみなすまでの時間。
	StalledAfter = 30 * time.Second
	batchLimit   = 100
)

// Clock は現在時刻を返す。
type Clock func() time.Time

type Store interface {
	InTx(ctx context.Context, fn func(Tx) error) error
	// ListShops は、区画ごとに最新の店舗を、棚ごとに最新の陳列とともに返す。
	ListShops(ctx context.Context, player domain.PlayerID) ([]ShopState, error)
}

// Tx の処理は、互いに待ち合わないように、必ず陳列、販売、買い物、店舗の順にロックする。
type Tx interface {
	MarkProcessed(ctx context.Context, eventID string) (bool, error)
	// SaveParcel は、保存済みの版より新しい場合だけ区画の複製を更新し、更新したかを返す。
	SaveParcel(ctx context.Context, parcel domain.Parcel) (bool, error)
	// LockParcel は区画をロックして返す。知らない区画ならErrParcelNotFoundを返す。
	LockParcel(ctx context.Context, id domain.ParcelID) (domain.Parcel, error)
	// IsParcelInUse は、区画の店舗をロックし、設置の途中か、棚に商品があるかを返す。
	IsParcelInUse(ctx context.Context, id domain.ParcelID) (bool, error)

	// HasShop は、設置中のものを含め、区画に店舗があるかを返す。
	HasShop(ctx context.Context, parcel domain.ParcelID) (bool, error)
	// RemoveShop は、区画の店舗を撤去してIDを返す。なければErrShopNotFoundを返す。
	RemoveShop(ctx context.Context, parcel domain.ParcelID) (domain.ShopID, error)
	// FindShopByKey は、キーが未使用ならErrShopNotFoundを返す。
	FindShopByKey(ctx context.Context, player domain.PlayerID, key string) (domain.Shop, error)
	// LockShop は店舗をロックして返す。なければErrShopNotFoundを返す。
	LockShop(ctx context.Context, id domain.ShopID) (domain.Shop, error)
	// LockStalledShops は、最後の依頼がbefore以前で、Walletの結果を待っている店舗を返す。
	LockStalledShops(ctx context.Context, before time.Time, limit int) ([]domain.Shop, error)
	AddShop(ctx context.Context, shop domain.Shop, key string, requestedAt time.Time) error
	// SaveShop は状態と、最後に依頼した時刻を保存する。
	SaveShop(ctx context.Context, shop domain.Shop, requestedAt time.Time) error

	// IsOccupied は、棚に終わっていない陳列があるかを返す。
	IsOccupied(ctx context.Context, shop domain.ShopID, shelf int64) (bool, error)
	// FindDisplayByKey は、キーが未使用ならErrDisplayNotFoundを返す。
	FindDisplayByKey(ctx context.Context, player domain.PlayerID, key string) (domain.Display, error)
	// LockDisplay は陳列をロックして返す。なければErrDisplayNotFoundを返す。
	LockDisplay(ctx context.Context, id domain.DisplayID) (domain.Display, error)
	// LockDisplayOfSale は、販売した陳列をロックして返す。販売がなければErrDisplayNotFoundを返す。
	LockDisplayOfSale(ctx context.Context, id domain.SaleID) (domain.Display, error)
	// SaveReferencePrices は、区画ごとに、保存済みの日付より古くなければ上書きする。
	SaveReferencePrices(ctx context.Context, date int64, prices map[domain.ParcelID]domain.Money) error
	// LockCheapestDisplays は、販売中で残りのある陳列を、安い順、同じ価格なら参考地価の高い順、地価も同じなら先に並べた順に返す。
	LockCheapestDisplays(ctx context.Context, item domain.ItemID, limit int64) ([]domain.Display, error)
	// LockStalledDisplays は、最後の依頼がbefore以前で、Inventoryの結果を待っている陳列を返す。
	// 途中の販売がある取り下げは、まだ解除を依頼していないため含めない。
	LockStalledDisplays(ctx context.Context, before time.Time, limit int) ([]domain.Display, error)
	AddDisplay(ctx context.Context, display domain.Display, key string, requestedAt time.Time) error
	// SaveDisplay は状態、残りと、最後に依頼した時刻を保存する。
	SaveDisplay(ctx context.Context, display domain.Display, requestedAt time.Time) error

	// AddPurchase は、住民の買い物を記録する。すでにあればfalseを返す。
	AddPurchase(ctx context.Context, id domain.PurchaseID) (bool, error)
	// DecidePurchase は、買い物をロックし、すべての販売で代金の確保の結果が出ていれば、買えた数を保存して返す。
	// 結果を待つ販売があればfalseを返す。
	DecidePurchase(ctx context.Context, id domain.PurchaseID) (bought int64, decided bool, err error)
	// HasPendingSale は、陳列に代金の確保待ちか出庫待ちの販売があるかを返す。
	HasPendingSale(ctx context.Context, display domain.DisplayID) (bool, error)
	// LockSale は販売をロックして返す。なければErrSaleNotFoundを返す。
	LockSale(ctx context.Context, id domain.SaleID) (domain.Sale, error)
	// LockStalledSales は、最後の依頼がbefore以前で、結果を待っている販売を返す。
	LockStalledSales(ctx context.Context, before time.Time, limit int) ([]domain.Sale, error)
	AddSale(ctx context.Context, sale domain.Sale, requestedAt time.Time) error
	// SaveSale は状態と、最後に依頼した時刻を保存する。
	SaveSale(ctx context.Context, sale domain.Sale, requestedAt time.Time) error

	// RefreshShopView は、店舗をロックして版を1つ進め、買い物の回数を加えて、外から見える様子を返す。
	RefreshShopView(ctx context.Context, id domain.ShopID, visits int64) (ShopView, error)
	AppendEvent(ctx context.Context, event Event) error
}

// ShopState は、店舗と、棚ごとに最新の陳列。Displaysは棚の番号の順で、使ったことのない棚を含まない。
type ShopState struct {
	Shop     domain.Shop
	Displays []domain.Display
}

// ShopView は、全員の地図に見せる店舗の様子。売れた品目、数、代金は含めない。
type ShopView struct {
	Shop    domain.ShopID   `json:"shopId"`
	Parcel  domain.ParcelID `json:"parcelId"`
	Stocked bool            `json:"stocked"`
	Visits  int64           `json:"visits"` // 住民が買い物に来た回数の合計
	Removed bool            `json:"removed,omitempty"`
	Version int64           `json:"version"`
}

type Service struct {
	store    Store
	now      Clock
	calendar domain.Calendar
}

func NewService(store Store, now Clock, calendar domain.Calendar) *Service {
	return &Service{store, now, calendar}
}

// GameTime は現在のゲーム内時間と、現実の1秒で進む秒数を返す。
func (s *Service) GameTime() (domain.GameTime, int64) {
	return s.calendar.At(s.now()), s.calendar.Rate
}

func (s *Service) today() int64 { return s.calendar.At(s.now()).Date() }

func (s *Service) ListShops(ctx context.Context, player domain.PlayerID) ([]ShopState, error) {
	return s.store.ListShops(ctx, player)
}

// InstallShop は店舗の設置を受け付ける。使えるのは、Walletが代金を確保した後になる。
// 同じキーでの再送には、最初に受け付けた設置を返す。
func (s *Service) InstallShop(ctx context.Context, player domain.PlayerID, parcelID domain.ParcelID, key string) (shop domain.Shop, err error) {
	err = s.store.InTx(ctx, func(tx Tx) error {
		// 同じ区画への設置は、このロックで1つずつ処理する
		parcel, err := tx.LockParcel(ctx, parcelID)
		if err != nil {
			return err
		}
		existing, err := tx.FindShopByKey(ctx, player, key)
		if err == nil {
			if existing.Parcel != parcelID {
				return ErrKeyReused
			}
			shop = existing
			return nil
		}
		if !errors.Is(err, domain.ErrShopNotFound) {
			return err
		}
		if shop, err = parcel.InstallShop(domain.ShopID(uuid.NewV7().String()), player); err != nil {
			return err
		}
		if exists, err := tx.HasShop(ctx, parcelID); err != nil {
			return err
		} else if exists {
			return domain.ErrShopExists
		}
		if err := tx.AddShop(ctx, shop, key, s.now()); err != nil {
			return err
		}
		return s.requestForShop(ctx, tx, shop)
	})
	return shop, err
}

// PlaceDisplay は棚への陳列を受け付ける。販売が始まるのは、Inventoryが在庫を引き当てた後になる。
// 同じキーでの再送には、最初に受け付けた陳列を返す。
func (s *Service) PlaceDisplay(ctx context.Context, player domain.PlayerID, id domain.ShopID, shelf int64, item domain.ItemID, unitPrice domain.Money, quantity int64, key string) (display domain.Display, err error) {
	err = s.store.InTx(ctx, func(tx Tx) error {
		// 同じ店舗での陳列は、このロックで1つずつ処理する
		shop, err := tx.LockShop(ctx, id)
		if err != nil {
			return err
		}
		existing, err := tx.FindDisplayByKey(ctx, player, key)
		if err == nil {
			if existing.Shop != id || existing.Shelf != shelf || existing.Item != item || existing.UnitPrice != unitPrice || existing.Quantity != quantity {
				return ErrKeyReused
			}
			display = existing
			return nil
		}
		if !errors.Is(err, domain.ErrDisplayNotFound) {
			return err
		}
		if display, err = shop.Place(domain.DisplayID(uuid.NewV7().String()), player, shelf, item, unitPrice, quantity); err != nil {
			return err
		}
		if occupied, err := tx.IsOccupied(ctx, id, shelf); err != nil {
			return err
		} else if occupied {
			return domain.ErrShelfOccupied
		}
		if err := tx.AddDisplay(ctx, display, key, s.now()); err != nil {
			return err
		}
		return s.requestForDisplay(ctx, tx, display)
	})
	return display, err
}

// WithdrawDisplay は販売を止める。残りは、出庫待ちの販売が終わってから在庫に戻す。
func (s *Service) WithdrawDisplay(ctx context.Context, player domain.PlayerID, id domain.DisplayID) (display domain.Display, err error) {
	err = s.store.InTx(ctx, func(tx Tx) error {
		if display, err = tx.LockDisplay(ctx, id); err != nil {
			return err
		}
		changed, err := display.Withdraw(player)
		if err != nil || !changed {
			return err
		}
		return s.saveAndRequestDisplay(ctx, tx, display)
	})
	return display, err
}

// inBatches は、fnが上限の件数を処理しなくなるまで、別のトランザクションで繰り返す。
func (s *Service) inBatches(ctx context.Context, fn func(Tx) (int, error)) (count int, err error) {
	for {
		var n int
		err := s.store.InTx(ctx, func(tx Tx) (err error) {
			n, err = fn(tx)
			return err
		})
		if err != nil {
			return count, err
		}
		count += n
		if n < batchLimit {
			return count, nil
		}
	}
}

// ResendStalled は、結果が届かない依頼を同じIDで再送し、その件数を返す。
func (s *Service) ResendStalled(ctx context.Context) (count int, err error) {
	before := s.now().Add(-StalledAfter)
	for _, resend := range []func(Tx) (int, error){
		func(tx Tx) (int, error) { return resendAll(ctx, before, tx.LockStalledShops, tx, s.saveAndRequestShop) },
		func(tx Tx) (int, error) {
			return resendAll(ctx, before, tx.LockStalledDisplays, tx, s.saveAndRequestDisplay)
		},
		func(tx Tx) (int, error) { return resendAll(ctx, before, tx.LockStalledSales, tx, s.saveAndRequestSale) },
	} {
		n, err := s.inBatches(ctx, resend)
		count += n
		if err != nil {
			return count, err
		}
	}
	return count, nil
}

func resendAll[T any](ctx context.Context, before time.Time, lock func(context.Context, time.Time, int) ([]T, error), tx Tx, request func(context.Context, Tx, T) error) (int, error) {
	stalled, err := lock(ctx, before, batchLimit)
	if err != nil {
		return 0, err
	}
	for _, item := range stalled {
		if err := request(ctx, tx, item); err != nil {
			return 0, err
		}
	}
	return len(stalled), nil
}

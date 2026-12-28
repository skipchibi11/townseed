// Package application はBuildingサービスのユースケースを提供する。
package application

import (
	"context"
	"errors"
	"time"
	"uuid"

	"github.com/townseed/townseed/services/building/internal/domain"
)

// ErrKeyReused は、同じIdempotency-Keyが別の内容で使われたことを表す。
var ErrKeyReused = errors.New("idempotency key was used for another request")

// ErrPaymentNotFound は、家賃の支払いがないことを表す。
var ErrPaymentNotFound = errors.New("rent payment is not found")

const (
	// StalledAfter は、依頼の結果が届かないとみなすまでの時間。
	StalledAfter = 30 * time.Second
	batchLimit   = 100
)

// Clock は現在時刻を返す。
type Clock func() time.Time

type Store interface {
	InTx(ctx context.Context, fn func(Tx) error) error
	// ListHouses は、区画ごとに最新の住宅を返す。
	ListHouses(ctx context.Context, player domain.PlayerID) ([]HouseState, error)
}

type Tx interface {
	MarkProcessed(ctx context.Context, eventID string) (bool, error)
	// SaveParcel は、保存済みの版より新しい場合だけ区画の複製を更新し、更新したかを返す。
	SaveParcel(ctx context.Context, parcel domain.Parcel) (bool, error)
	// LockParcel は区画をロックして返す。知らない区画ならErrParcelNotFoundを返す。
	LockParcel(ctx context.Context, id domain.ParcelID) (domain.Parcel, error)
	// IsParcelInUse は、区画の住宅をロックし、建築の手続き中か、建築中かを返す。
	IsParcelInUse(ctx context.Context, id domain.ParcelID) (bool, error)
	// SaveReferencePrices は、区画ごとに、保存済みの日付より古くなければ上書きする。
	SaveReferencePrices(ctx context.Context, date int64, prices map[domain.ParcelID]domain.Money) error

	// HasHouse は、建築中のものを含め、区画に住宅があるかを返す。
	HasHouse(ctx context.Context, parcel domain.ParcelID) (bool, error)
	// RemoveHouse は、区画の住宅を撤去してIDを返す。なければErrHouseNotFoundを返す。
	RemoveHouse(ctx context.Context, parcel domain.ParcelID) (domain.HouseID, error)
	// FindHouseByKey は、キーが未使用ならErrHouseNotFoundを返す。
	FindHouseByKey(ctx context.Context, player domain.PlayerID, key string) (domain.House, error)
	// LockHouse は住宅をロックして返す。なければErrHouseNotFoundを返す。
	LockHouse(ctx context.Context, id domain.HouseID) (domain.House, error)
	// LockDueHouses は、期限がnow以前の建築中のものを、期限の順に返す。
	LockDueHouses(ctx context.Context, now domain.GameTime, limit int) ([]domain.House, error)
	// LockStalledHouses は、最後の依頼がbefore以前で、Walletの結果を待っている住宅を返す。
	LockStalledHouses(ctx context.Context, before time.Time, limit int) ([]domain.House, error)
	AddHouse(ctx context.Context, house domain.House, key string, requestedAt time.Time) error
	SaveHouse(ctx context.Context, house domain.House) error
	SaveHouseRequest(ctx context.Context, id domain.HouseID, requestedAt time.Time) error
	// RefreshHouseView は、住宅の版を1つ進め、外から見える様子を返す。
	RefreshHouseView(ctx context.Context, id domain.HouseID) (HouseView, error)

	// AddRent は、1日分の家賃を記録する。同じIDの記録がすでにあればfalseを返す。
	AddRent(ctx context.Context, rent domain.Rent) (bool, error)
	// ListOccupied は、その日に人が住む家を返す。参考地価の高い順、同じなら完成が早い順に選ぶ。
	ListOccupied(ctx context.Context, rent domain.Rent) ([]domain.House, error)
	AddPayment(ctx context.Context, payment domain.Payment, date int64, requestedAt time.Time) error
	// LockPayment は、支払いを、その日の家賃とともにロックして返す。なければErrPaymentNotFoundを返す。
	LockPayment(ctx context.Context, id domain.PaymentID) (domain.Payment, error)
	SavePayment(ctx context.Context, payment domain.Payment, requestedAt time.Time) error
	// LockStalledPayments は、最後の依頼がbefore以前で、Walletの結果を待っている支払いを返す。
	LockStalledPayments(ctx context.Context, before time.Time, limit int) ([]domain.Payment, error)
	// CloseRent は、すべての支払いの可否が決まっていれば、払えた合計を記録する。
	// 今回初めて決まればclosedがtrueになり、まだ決まっていないか、すでに記録済みならfalseになる。
	CloseRent(ctx context.Context, id domain.RentID) (paid domain.Money, closed bool, err error)
	// FindPaidRent は、記録済みの合計を返す。まだ決まっていなければfalseを返す。
	FindPaidRent(ctx context.Context, id domain.RentID) (domain.Money, bool, error)

	AppendEvent(ctx context.Context, event Event) error
}

// HouseState は、住宅と、最後に家賃を計算した日に人が住んでいたか。
type HouseState struct {
	House    domain.House
	Occupied bool
}

// HouseView は、ほかのサービスに知らせる住宅の様子。
type HouseView struct {
	House     domain.HouseID  `json:"houseId"`
	Parcel    domain.ParcelID `json:"parcelId"`
	Completed bool            `json:"completed"`
	Removed   bool            `json:"removed,omitempty"`
	Version   int64           `json:"version"`
}

type Service struct {
	store    Store
	now      Clock
	calendar domain.Calendar
}

func NewService(store Store, now Clock, calendar domain.Calendar) *Service {
	return &Service{store, now, calendar}
}

// ConstructionTime は、今から建てる住宅にかかるゲーム内の秒数を返す。
func (s *Service) ConstructionTime() domain.GameTime {
	return s.calendar.Work(domain.ConstructionTime)
}

// GameTime は現在のゲーム内時間と、現実の1秒で進む秒数を返す。
func (s *Service) GameTime() (domain.GameTime, int64) {
	return s.calendar.At(s.now()), s.calendar.Rate
}

func (s *Service) ListHouses(ctx context.Context, player domain.PlayerID) ([]HouseState, error) {
	return s.store.ListHouses(ctx, player)
}

// Build は住宅の建築を受け付ける。始まるのは、Walletが代金を確保した後になる。
// 同じキーでの再送には、最初に受け付けた建築を返す。
func (s *Service) Build(ctx context.Context, player domain.PlayerID, parcelID domain.ParcelID, key string) (house domain.House, err error) {
	err = s.store.InTx(ctx, func(tx Tx) error {
		// 同じ区画への建築は、このロックで1つずつ処理する
		parcel, err := tx.LockParcel(ctx, parcelID)
		if err != nil {
			return err
		}
		existing, err := tx.FindHouseByKey(ctx, player, key)
		if err == nil {
			if existing.Parcel != parcelID {
				return ErrKeyReused
			}
			house = existing
			return nil
		}
		if !errors.Is(err, domain.ErrHouseNotFound) {
			return err
		}
		if house, err = parcel.Build(domain.HouseID(uuid.NewV7().String()), player); err != nil {
			return err
		}
		if exists, err := tx.HasHouse(ctx, parcelID); err != nil {
			return err
		} else if exists {
			return domain.ErrHouseExists
		}
		if err := tx.AddHouse(ctx, house, key, s.now()); err != nil {
			return err
		}
		return s.requestForHouse(ctx, tx, house)
	})
	return house, err
}

// CompleteDueHouses は、期限を過ぎた住宅を完成させ、その件数を返す。
// 停止中に期限を過ぎたものも、次に呼ばれたときに処理する。
func (s *Service) CompleteDueHouses(ctx context.Context) (int, error) {
	now := s.calendar.At(s.now())
	return s.inBatches(ctx, func(tx Tx) (int, error) {
		houses, err := tx.LockDueHouses(ctx, now, batchLimit)
		if err != nil {
			return 0, err
		}
		for _, house := range houses {
			if err := house.Complete(now); err != nil {
				return 0, err
			}
			if err := tx.SaveHouse(ctx, house); err != nil {
				return 0, err
			}
			if err := s.announceHouse(ctx, tx, house.ID); err != nil {
				return 0, err
			}
		}
		return len(houses), nil
	})
}

// ResendStalled は、結果が届かない依頼を同じIDで再送し、その件数を返す。
func (s *Service) ResendStalled(ctx context.Context) (int, error) {
	before := s.now().Add(-StalledAfter)
	houses, err := s.inBatches(ctx, func(tx Tx) (int, error) {
		houses, err := tx.LockStalledHouses(ctx, before, batchLimit)
		if err != nil {
			return 0, err
		}
		for _, house := range houses {
			if err := tx.SaveHouseRequest(ctx, house.ID, s.now()); err != nil {
				return 0, err
			}
			if err := s.requestForHouse(ctx, tx, house); err != nil {
				return 0, err
			}
		}
		return len(houses), nil
	})
	if err != nil {
		return houses, err
	}
	payments, err := s.inBatches(ctx, func(tx Tx) (int, error) {
		payments, err := tx.LockStalledPayments(ctx, before, batchLimit)
		if err != nil {
			return 0, err
		}
		for _, payment := range payments {
			if err := s.saveAndRequestPayment(ctx, tx, payment); err != nil {
				return 0, err
			}
		}
		return len(payments), nil
	})
	return houses + payments, err
}

// inBatches は、1回に処理した件数が上限に満たなくなるまで、fnを別々のトランザクションで繰り返す。
func (s *Service) inBatches(ctx context.Context, fn func(Tx) (int, error)) (count int, err error) {
	for {
		n := 0
		if err := s.store.InTx(ctx, func(tx Tx) (err error) {
			n, err = fn(tx)
			return err
		}); err != nil {
			return count, err
		}
		if count += n; n < batchLimit {
			return count, nil
		}
	}
}

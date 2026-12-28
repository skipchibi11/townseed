// Package application はPopulationサービスのユースケースを提供する。
package application

import (
	"context"
	"encoding/json"
	"errors"
	"time"
	"uuid"

	"github.com/townseed/townseed/services/population/internal/domain"
)

// ErrNotStarted は、起動の直後で、まだ最初の日を記録していないことを表す。
var ErrNotStarted = errors.New("population is not recorded yet")

const (
	// StalledAfter は、Wallet、Building、Shopの結果が届かない依頼を再送するまでの時間。
	StalledAfter = 30 * time.Second
	batchLimit   = 100
)

// Clock は現在時刻を返す。
type Clock func() time.Time

type Store interface {
	InTx(ctx context.Context, fn func(Tx) error) error
	// LastDays は、新しい順に最大limit日を返す。
	LastDays(ctx context.Context, limit int) ([]domain.Census, error)
	CountHomes(ctx context.Context) (domain.Homes, error)
}

type Tx interface {
	MarkProcessed(ctx context.Context, eventID string) (bool, error)
	// SaveParcel は、保存済みの版より新しい場合だけ、区画に所有者がいるかを保存する。
	SaveParcel(ctx context.Context, id domain.ParcelID, owned bool, version int64) error
	CountHomes(ctx context.Context) (domain.Homes, error)
	// SaveHouse は、保存済みの版より新しい場合だけ、区画に完成した住宅があるかを保存する。
	SaveHouse(ctx context.Context, id domain.ParcelID, completed bool, version int64) error
	// LockLastDay は、最後の日をロックして返す。記録がなければfalseを返す。
	LockLastDay(ctx context.Context) (domain.Census, bool, error)
	// AddDay は、日と、その日の発行のIDを保存する。その日がすでにあればfalseを返す。
	AddDay(ctx context.Context, day domain.Census, allowanceID string, requestedAt time.Time) (bool, error)
	// CompleteAllowance は、発行された金額を保存する。知らないIDは無視する。
	CompleteAllowance(ctx context.Context, allowanceID string, issued domain.Money) error
	// LockStalledAllowances は、before以前に依頼して結果が届いていない日をロックし、発行のIDとともに返す。
	LockStalledAllowances(ctx context.Context, before time.Time, limit int) (map[string]domain.Census, error)
	SaveAllowanceRequest(ctx context.Context, allowanceID string, requestedAt time.Time) error
	// AddRent は、その日の家賃のIDを保存する。すでに依頼していればfalseを返す。
	AddRent(ctx context.Context, date int64, rentID string, requestedAt time.Time) (bool, error)
	// CompleteRent は、払えた家賃の合計を保存する。知らないIDは無視する。
	CompleteRent(ctx context.Context, rentID string, paid domain.Money) error
	// LockStalledRents は、before以前に依頼して家賃の結果が届いていない日をロックし、家賃のIDとともに返す。
	LockStalledRents(ctx context.Context, before time.Time, limit int) (map[string]domain.Census, error)
	SaveRentRequest(ctx context.Context, rentID string, requestedAt time.Time) error
	// IsWaiting は、その日の発行、家賃、買い物のいずれかの結果を待っているかを返す。
	IsWaiting(ctx context.Context, date int64) (bool, error)
	SaveHours(ctx context.Context, day domain.Census) error
	AddPurchase(ctx context.Context, purchase Purchase, wanted int64, requestedAt time.Time) error
	// CompletePurchase は、買えた数を保存し、その日の記録に加える。知らないIDと、記録済みのIDは無視する。
	CompletePurchase(ctx context.Context, id string, bought int64) error
	// LockStalledPurchases は、before以前に依頼して結果が届いていない買い物を返す。
	LockStalledPurchases(ctx context.Context, before time.Time, limit int) ([]Purchase, error)
	SavePurchaseRequest(ctx context.Context, id string, requestedAt time.Time) error
	AppendEvent(ctx context.Context, event Event) error
}

// Purchase は、ある日のFromからToまでの時間の分をまとめた、住民の買い物。
type Purchase struct {
	ID               string
	Date, Population int64
	From, To         int64
}

func (p Purchase) demands() []domain.Demand {
	day := domain.Census{Date: p.Date, Population: p.Population, Hours: p.From}
	return day.Shop(p.To)
}

type Service struct {
	store    Store
	now      Clock
	calendar domain.Calendar
}

func NewService(store Store, now Clock, calendar domain.Calendar) *Service {
	return &Service{store, now, calendar}
}

// Summary は、今の街の人口と、前の日の満足度。
type Summary struct {
	Today        domain.Census
	Limit        int64
	Satisfaction *int64 // 前の日の買い物の記録がなければnil
}

func (s *Service) Summary(ctx context.Context) (Summary, error) {
	days, err := s.store.LastDays(ctx, 2)
	if err != nil {
		return Summary{}, err
	}
	if len(days) == 0 {
		return Summary{}, ErrNotStarted
	}
	homes, err := s.store.CountHomes(ctx)
	if err != nil {
		return Summary{}, err
	}
	summary := Summary{Today: days[0], Limit: homes.Limit()}
	if len(days) == 2 {
		if percent, ok := days[1].Satisfaction(); ok {
			summary.Satisfaction = &percent
		}
	}
	return summary, nil
}

type allowanceRequestedData struct {
	AllowanceID string       `json:"allowanceId"`
	Amount      domain.Money `json:"amount"`
	Limit       domain.Money `json:"limit"`
}

type allowanceCompletedData struct {
	AllowanceID string       `json:"allowanceId"`
	Issued      domain.Money `json:"issued"`
}

type rentRequestedData struct {
	RentID     string `json:"rentId"`
	Date       int64  `json:"date"`
	Population int64  `json:"population"`
}

type rentCompletedData struct {
	RentID string       `json:"rentId"`
	Paid   domain.Money `json:"paid"`
}

type houseUpdatedData struct {
	HouseID   string          `json:"houseId"`
	ParcelID  domain.ParcelID `json:"parcelId"`
	Completed bool            `json:"completed"`
	Removed   bool            `json:"removed,omitempty"`
	Version   int64           `json:"version"`
}

type purchaseItem struct {
	Item     domain.ItemID `json:"item"`
	Quantity int64         `json:"quantity"`
}

type purchaseRequestedData struct {
	PurchaseID string         `json:"purchaseId"`
	Items      []purchaseItem `json:"items"`
}

type purchaseCompletedData struct {
	PurchaseID string `json:"purchaseId"`
	Bought     int64  `json:"bought"`
}

type populationUpdatedData struct {
	Population int64 `json:"population"`
	Version    int64 `json:"version"`
}

type parcelOwnerChangedData struct {
	ParcelID domain.ParcelID `json:"parcelId"`
	OwnerID  *string         `json:"ownerId"` // 所有者がいなくなった場合はnil
	Use      *string         `json:"use"`
	Version  int64           `json:"version"`
}

// Advance は、過ぎた時間の分の買い物を依頼し、1日分の結果がそろった日から次の日へ進む。始めた日数を返す。
// 停止中に過ぎた日も1日ずつ処理する。結果を待つ間は進まず、次に呼ばれたときに続きから処理する。
func (s *Service) Advance(ctx context.Context) (count int, err error) {
	now := s.calendar.At(s.now())
	for {
		more, started := false, false
		err := s.store.InTx(ctx, func(tx Tx) (err error) {
			more, started, err = s.step(ctx, tx, now)
			return err
		})
		if err != nil {
			return count, err
		}
		if started {
			count++
		}
		if !more {
			return count, nil
		}
	}
}

// step は、家賃の依頼、買い物の依頼、次の日の開始のうち1つだけを進める。今できることがなければmoreはfalseになる。
// ほかの処理が同じ日を始めていれば、startedはfalseになる。
func (s *Service) step(ctx context.Context, tx Tx, now domain.GameTime) (more, started bool, err error) {
	today := now.Date()
	day, found, err := tx.LockLastDay(ctx)
	if err != nil {
		return false, false, err
	}
	if !found {
		started, err = s.startDay(ctx, tx, domain.FirstDay(today))
		return true, started, err
	}
	// 住民は、その日の通貨を受け取ってから買い物をする
	if waiting, err := tx.IsWaiting(ctx, day.Date); err != nil || waiting {
		return false, false, err
	}
	// 買い物で残高が減る前に、家賃を払う
	rentID := uuid.NewV7().String()
	if added, err := tx.AddRent(ctx, day.Date, rentID, s.now()); err != nil {
		return false, false, err
	} else if added {
		return true, false, s.requestRent(ctx, tx, rentID, day)
	}
	until := now.Hour()
	if day.Date < today {
		until = domain.HoursPerDay
	}
	if day.Date <= today && day.Hours < until {
		return true, false, s.shop(ctx, tx, day, until)
	}
	if day.Date >= today {
		return false, false, nil
	}
	homes, err := tx.CountHomes(ctx)
	if err != nil {
		return false, false, err
	}
	started, err = s.startDay(ctx, tx, day.Next(homes.Limit()))
	return true, started, err
}

func (s *Service) startDay(ctx context.Context, tx Tx, day domain.Census) (bool, error) {
	id := uuid.NewV7().String()
	if started, err := tx.AddDay(ctx, day, id, s.now()); err != nil || !started {
		return false, err
	}
	// 通知が失われても次の日に正しくなるよう、人口が変わらない日も知らせる
	updated := newEvent(ctx, s.now(), "population.population_updated.v1", "population", populationUpdatedData{day.Population, day.Date + 1})
	if err := tx.AppendEvent(ctx, updated); err != nil {
		return false, err
	}
	return true, s.requestAllowance(ctx, tx, id, day)
}

// shop は、until時までの分の買い物を1つにまとめて依頼する。欲しい物がなければ、時間だけを進める。
func (s *Service) shop(ctx context.Context, tx Tx, day domain.Census, until int64) error {
	purchase := Purchase{ID: uuid.NewV7().String(), Date: day.Date, Population: day.Population, From: day.Hours, To: until}
	var wanted int64
	for _, d := range day.Shop(until) {
		wanted += d.Quantity
	}
	if err := tx.SaveHours(ctx, day); err != nil || wanted == 0 {
		return err
	}
	if err := tx.AddPurchase(ctx, purchase, wanted, s.now()); err != nil {
		return err
	}
	return s.requestPurchase(ctx, tx, purchase)
}

func (s *Service) requestPurchase(ctx context.Context, tx Tx, purchase Purchase) error {
	data := purchaseRequestedData{PurchaseID: purchase.ID}
	for _, d := range purchase.demands() {
		data.Items = append(data.Items, purchaseItem(d))
	}
	return tx.AppendEvent(ctx, newEvent(ctx, s.now(), "shop.purchase_requested.v1", purchase.ID, data))
}

func (s *Service) requestAllowance(ctx context.Context, tx Tx, id string, day domain.Census) error {
	amount, limit := day.Allowance()
	return tx.AppendEvent(ctx, newEvent(ctx, s.now(), "wallet.allowance_requested.v1", id, allowanceRequestedData{id, amount, limit}))
}

func (s *Service) requestRent(ctx context.Context, tx Tx, id string, day domain.Census) error {
	return tx.AppendEvent(ctx, newEvent(ctx, s.now(), "building.rent_requested.v1", id, rentRequestedData{id, day.Date, day.Population}))
}

// ResendStalled は、結果が届かない発行、家賃、買い物の依頼を同じIDで再送し、その件数を返す。
func (s *Service) ResendStalled(ctx context.Context) (count int, err error) {
	before := s.now().Add(-StalledAfter)
	for _, resend := range []func(context.Context, Tx, time.Time) (int, error){s.resendAllowances, s.resendRents, s.resendPurchases} {
		for {
			n := 0
			err := s.store.InTx(ctx, func(tx Tx) (err error) {
				n, err = resend(ctx, tx, before)
				return err
			})
			if err != nil {
				return count, err
			}
			count += n
			if n < batchLimit {
				break
			}
		}
	}
	return count, nil
}

func (s *Service) resendAllowances(ctx context.Context, tx Tx, before time.Time) (int, error) {
	stalled, err := tx.LockStalledAllowances(ctx, before, batchLimit)
	if err != nil {
		return 0, err
	}
	for id, day := range stalled {
		if err := s.requestAllowance(ctx, tx, id, day); err != nil {
			return 0, err
		}
		if err := tx.SaveAllowanceRequest(ctx, id, s.now()); err != nil {
			return 0, err
		}
	}
	return len(stalled), nil
}

func (s *Service) resendRents(ctx context.Context, tx Tx, before time.Time) (int, error) {
	stalled, err := tx.LockStalledRents(ctx, before, batchLimit)
	if err != nil {
		return 0, err
	}
	for id, day := range stalled {
		if err := s.requestRent(ctx, tx, id, day); err != nil {
			return 0, err
		}
		if err := tx.SaveRentRequest(ctx, id, s.now()); err != nil {
			return 0, err
		}
	}
	return len(stalled), nil
}

func (s *Service) resendPurchases(ctx context.Context, tx Tx, before time.Time) (int, error) {
	stalled, err := tx.LockStalledPurchases(ctx, before, batchLimit)
	if err != nil {
		return 0, err
	}
	for _, purchase := range stalled {
		if err := s.requestPurchase(ctx, tx, purchase); err != nil {
			return 0, err
		}
		if err := tx.SavePurchaseRequest(ctx, purchase.ID, s.now()); err != nil {
			return 0, err
		}
	}
	return len(stalled), nil
}

// HandleEvent は、区画の所有者と住宅の変更と、発行、家賃、買い物の結果を処理する。関係のない種類は無視する。
func (s *Service) HandleEvent(ctx context.Context, event InboundEvent) error {
	switch event.Type {
	case "land.parcel_owner_changed.v1":
		return handle(ctx, s, event, func(tx Tx, data parcelOwnerChangedData) error {
			if data.OwnerID != nil && *data.OwnerID == "" {
				return errors.New("ownerId is empty")
			}
			return tx.SaveParcel(ctx, data.ParcelID, data.OwnerID != nil, data.Version)
		})
	case "wallet.allowance_completed.v1":
		return handle(ctx, s, event, func(tx Tx, data allowanceCompletedData) error {
			return tx.CompleteAllowance(ctx, data.AllowanceID, data.Issued)
		})
	case "building.house_updated.v1":
		return handle(ctx, s, event, func(tx Tx, data houseUpdatedData) error {
			if data.Version < 1 {
				return errors.New("version is invalid")
			}
			return tx.SaveHouse(ctx, data.ParcelID, data.Completed && !data.Removed, data.Version)
		})
	case "building.rent_completed.v1":
		return handle(ctx, s, event, func(tx Tx, data rentCompletedData) error {
			return tx.CompleteRent(ctx, data.RentID, data.Paid)
		})
	case "shop.purchase_completed.v1":
		return handle(ctx, s, event, func(tx Tx, data purchaseCompletedData) error {
			return tx.CompletePurchase(ctx, data.PurchaseID, data.Bought)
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

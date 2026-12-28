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
	// StalledAfter は、Walletの結果が届かない依頼を再送するまでの時間。
	StalledAfter = 30 * time.Second
	batchLimit   = 100
)

// Clock は現在時刻を返す。
type Clock func() time.Time

type Store interface {
	InTx(ctx context.Context, fn func(Tx) error) error
	// LastDays は、新しい順に最大limit日を返す。
	LastDays(ctx context.Context, limit int) ([]domain.Census, error)
	CountOwnedParcels(ctx context.Context) (int64, error)
}

type Tx interface {
	MarkProcessed(ctx context.Context, eventID string) (bool, error)
	AddOwnedParcel(ctx context.Context, id domain.ParcelID) error
	CountOwnedParcels(ctx context.Context) (int64, error)
	// LastDay は、記録がなければfalseを返す。
	LastDay(ctx context.Context) (domain.Census, bool, error)
	// AddDay は、日と、その日の発行のIDを保存する。その日がすでにあればfalseを返す。
	AddDay(ctx context.Context, day domain.Census, allowanceID string, requestedAt time.Time) (bool, error)
	// CompleteAllowance は、発行された金額を保存する。知らないIDは無視する。
	CompleteAllowance(ctx context.Context, allowanceID string, issued domain.Money) error
	// LockStalledAllowances は、before以前に依頼して結果が届いていない日をロックし、発行のIDとともに返す。
	LockStalledAllowances(ctx context.Context, before time.Time, limit int) (map[string]domain.Census, error)
	SaveAllowanceRequest(ctx context.Context, allowanceID string, requestedAt time.Time) error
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
	parcels, err := s.store.CountOwnedParcels(ctx)
	if err != nil {
		return Summary{}, err
	}
	summary := Summary{Today: days[0], Limit: domain.Limit(parcels)}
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

type parcelOwnerChangedData struct {
	ParcelID domain.ParcelID `json:"parcelId"`
	OwnerID  string          `json:"ownerId"`
	Use      string          `json:"use"`
	Version  int64           `json:"version"`
}

// AdvanceDays は、今日までの日を1日ずつ始め、その日数を返す。
// 停止中に過ぎた日も、次に呼ばれたときに1回ずつ処理する。
func (s *Service) AdvanceDays(ctx context.Context) (count int, err error) {
	today := s.calendar.At(s.now()).Date()
	for {
		more, started := false, false
		err := s.store.InTx(ctx, func(tx Tx) (err error) {
			more, started, err = s.startNextDay(ctx, tx, today)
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

// startNextDay は、最後の日の次の日を始める。今日に追いついていればmoreはfalseになる。
// ほかの処理が同じ日を始めていれば、startedはfalseになる。
func (s *Service) startNextDay(ctx context.Context, tx Tx, today int64) (more, started bool, err error) {
	last, found, err := tx.LastDay(ctx)
	if err != nil || (found && last.Date >= today) {
		return false, false, err
	}
	day := domain.FirstDay(today)
	if found {
		parcels, err := tx.CountOwnedParcels(ctx)
		if err != nil {
			return false, false, err
		}
		day = last.Next(domain.Limit(parcels))
	}
	id := uuid.NewV7().String()
	if started, err = tx.AddDay(ctx, day, id, s.now()); err != nil || !started {
		return true, false, err
	}
	return true, true, s.requestAllowance(ctx, tx, id, day)
}

func (s *Service) requestAllowance(ctx context.Context, tx Tx, id string, day domain.Census) error {
	amount, limit := day.Allowance()
	return tx.AppendEvent(ctx, newEvent(ctx, s.now(), "wallet.allowance_requested.v1", id, allowanceRequestedData{id, amount, limit}))
}

// ResendStalled は、結果が届かない発行の依頼を同じIDで再送し、その件数を返す。
func (s *Service) ResendStalled(ctx context.Context) (count int, err error) {
	before := s.now().Add(-StalledAfter)
	for {
		n := 0
		err := s.store.InTx(ctx, func(tx Tx) error {
			stalled, err := tx.LockStalledAllowances(ctx, before, batchLimit)
			if err != nil {
				return err
			}
			for id, day := range stalled {
				if err := s.requestAllowance(ctx, tx, id, day); err != nil {
					return err
				}
				if err := tx.SaveAllowanceRequest(ctx, id, s.now()); err != nil {
					return err
				}
			}
			n = len(stalled)
			return nil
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

// HandleEvent は、区画の所有者の変更と、発行の結果を処理する。関係のない種類は無視する。
func (s *Service) HandleEvent(ctx context.Context, event InboundEvent) error {
	switch event.Type {
	case "land.parcel_owner_changed.v1":
		return handle(ctx, s, event, func(tx Tx, data parcelOwnerChangedData) error {
			if data.OwnerID == "" {
				return errors.New("ownerId is empty")
			}
			return tx.AddOwnedParcel(ctx, data.ParcelID)
		})
	case "wallet.allowance_completed.v1":
		return handle(ctx, s, event, func(tx Tx, data allowanceCompletedData) error {
			return tx.CompleteAllowance(ctx, data.AllowanceID, data.Issued)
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

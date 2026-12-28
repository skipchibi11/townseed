// Package application はProductionサービスのユースケースを提供する。
package application

import (
	"context"
	"errors"
	"time"
	"uuid"

	"github.com/townseed/townseed/services/production/internal/domain"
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
	// ListWorkshops は、区画ごとに最新の加工場を、最新の製造とともに返す。
	ListWorkshops(ctx context.Context, player domain.PlayerID) ([]WorkshopState, error)
	// GetRun は、なければErrRunNotFoundを返す。
	GetRun(ctx context.Context, id domain.RunID) (domain.Run, error)
}

type Tx interface {
	MarkProcessed(ctx context.Context, eventID string) (bool, error)
	// SaveParcel は、保存済みの版より新しい場合だけ区画の複製を更新し、更新したかを返す。
	SaveParcel(ctx context.Context, parcel domain.Parcel) (bool, error)
	// LockParcel は区画をロックして返す。知らない区画ならErrParcelNotFoundを返す。
	LockParcel(ctx context.Context, id domain.ParcelID) (domain.Parcel, error)
	// IsParcelInUse は、区画の加工場をロックし、設置の途中か、製造中かを返す。
	IsParcelInUse(ctx context.Context, id domain.ParcelID) (bool, error)

	// HasWorkshop は、設置中のものを含め、区画に加工場があるかを返す。
	HasWorkshop(ctx context.Context, parcel domain.ParcelID) (bool, error)
	// RemoveWorkshop は、区画の加工場を撤去してIDを返す。なければErrWorkshopNotFoundを返す。
	RemoveWorkshop(ctx context.Context, parcel domain.ParcelID) (domain.WorkshopID, error)
	// FindWorkshopByKey は、キーが未使用ならErrWorkshopNotFoundを返す。
	FindWorkshopByKey(ctx context.Context, player domain.PlayerID, key string) (domain.Workshop, error)
	// LockWorkshop は加工場をロックして返す。なければErrWorkshopNotFoundを返す。
	LockWorkshop(ctx context.Context, id domain.WorkshopID) (domain.Workshop, error)
	// LockStalledWorkshops は、最後の依頼がbefore以前で、Walletの結果を待っている加工場を返す。
	LockStalledWorkshops(ctx context.Context, before time.Time, limit int) ([]domain.Workshop, error)
	AddWorkshop(ctx context.Context, workshop domain.Workshop, key string, requestedAt time.Time) error
	// SaveWorkshop は状態と、最後に依頼した時刻を保存する。
	SaveWorkshop(ctx context.Context, workshop domain.Workshop, requestedAt time.Time) error

	// IsRunning は、加工場に終わっていない製造があるかを返す。
	IsRunning(ctx context.Context, workshop domain.WorkshopID) (bool, error)
	// FindRunByKey は、キーが未使用ならErrRunNotFoundを返す。
	FindRunByKey(ctx context.Context, player domain.PlayerID, key string) (domain.Run, error)
	// LockRun は製造をロックして返す。なければErrRunNotFoundを返す。
	LockRun(ctx context.Context, id domain.RunID) (domain.Run, error)
	// LockDueRuns は、期限がnow以前の製造中のものを、期限の順に返す。
	LockDueRuns(ctx context.Context, now domain.GameTime, limit int) ([]domain.Run, error)
	// LockStalledRuns は、最後の依頼がbefore以前で、Inventoryの結果を待っている製造を返す。
	LockStalledRuns(ctx context.Context, before time.Time, limit int) ([]domain.Run, error)
	AddRun(ctx context.Context, run domain.Run, key string, requestedAt time.Time) error
	// SaveRun は状態と期限と、最後に依頼した時刻を保存する。
	SaveRun(ctx context.Context, run domain.Run, requestedAt time.Time) error

	// RefreshWorkshopView は、加工場をロックして版を1つ進め、外から見える様子を返す。
	RefreshWorkshopView(ctx context.Context, id domain.WorkshopID) (WorkshopView, error)
	AppendEvent(ctx context.Context, event Event) error
}

// WorkshopState は、加工場と最新の製造。製造したことがなければRunはnil。
type WorkshopState struct {
	Workshop domain.Workshop
	Run      *domain.Run
}

// WorkshopView は、全員の地図に見せる加工場の様子。
type WorkshopView struct {
	Workshop domain.WorkshopID `json:"workshopId"`
	Parcel   domain.ParcelID   `json:"parcelId"`
	Working  bool              `json:"working"`
	Removed  bool              `json:"removed,omitempty"`
	Version  int64             `json:"version"`
}

type Service struct {
	store    Store
	now      Clock
	calendar domain.Calendar
}

func NewService(store Store, now Clock, calendar domain.Calendar) *Service {
	return &Service{store, now, calendar}
}

// MaxWork は、1件の製造にかかるゲーム内の秒数の上限を返す。0なら上限はない。
func (s *Service) MaxWork() domain.GameTime { return s.calendar.MaxWork() }

// GameTime は現在のゲーム内時間と、現実の1秒で進む秒数を返す。
func (s *Service) GameTime() (domain.GameTime, int64) {
	return s.calendar.At(s.now()), s.calendar.Rate
}

func (s *Service) ListWorkshops(ctx context.Context, player domain.PlayerID) ([]WorkshopState, error) {
	return s.store.ListWorkshops(ctx, player)
}

// GetRun は自分の製造を返す。ほかのプレイヤーの製造は、存在しないものとして扱う。
func (s *Service) GetRun(ctx context.Context, player domain.PlayerID, id domain.RunID) (domain.Run, error) {
	run, err := s.store.GetRun(ctx, id)
	if err == nil && run.Player != player {
		return domain.Run{}, domain.ErrRunNotFound
	}
	return run, err
}

// InstallWorkshop は加工場の設置を受け付ける。使えるのは、Walletが代金を確保した後になる。
// 同じキーでの再送には、最初に受け付けた設置を返す。
func (s *Service) InstallWorkshop(ctx context.Context, player domain.PlayerID, parcelID domain.ParcelID, key string) (workshop domain.Workshop, err error) {
	err = s.store.InTx(ctx, func(tx Tx) error {
		// 同じ区画への設置は、このロックで1つずつ処理する
		parcel, err := tx.LockParcel(ctx, parcelID)
		if err != nil {
			return err
		}
		existing, err := tx.FindWorkshopByKey(ctx, player, key)
		if err == nil {
			if existing.Parcel != parcelID {
				return ErrKeyReused
			}
			workshop = existing
			return nil
		}
		if !errors.Is(err, domain.ErrWorkshopNotFound) {
			return err
		}
		if workshop, err = parcel.InstallWorkshop(domain.WorkshopID(uuid.NewV7().String()), player); err != nil {
			return err
		}
		if exists, err := tx.HasWorkshop(ctx, parcelID); err != nil {
			return err
		} else if exists {
			return domain.ErrWorkshopExists
		}
		if err := tx.AddWorkshop(ctx, workshop, key, s.now()); err != nil {
			return err
		}
		return s.requestForWorkshop(ctx, tx, workshop)
	})
	return workshop, err
}

// StartRun は製造を受け付ける。始まるのは、Inventoryがすべての材料を出庫した後になる。
// 同じキーでの再送には、最初に受け付けた製造を返す。
func (s *Service) StartRun(ctx context.Context, player domain.PlayerID, id domain.WorkshopID, item domain.ItemID, batches int64, key string) (run domain.Run, err error) {
	recipe, err := domain.FindRecipe(item)
	if err != nil {
		return run, err
	}
	err = s.store.InTx(ctx, func(tx Tx) error {
		// 同じ加工場での製造の開始は、このロックで1つずつ処理する
		workshop, err := tx.LockWorkshop(ctx, id)
		if err != nil {
			return err
		}
		existing, err := tx.FindRunByKey(ctx, player, key)
		if err == nil {
			if existing.Workshop != id || existing.Recipe != item || existing.Batches != batches {
				return ErrKeyReused
			}
			run = existing
			return nil
		}
		if !errors.Is(err, domain.ErrRunNotFound) {
			return err
		}
		if run, err = workshop.StartRun(domain.RunID(uuid.NewV7().String()), player, recipe, batches); err != nil {
			return err
		}
		if running, err := tx.IsRunning(ctx, id); err != nil {
			return err
		} else if running {
			return domain.ErrWorkshopBusy
		}
		if err := tx.AddRun(ctx, run, key, s.now()); err != nil {
			return err
		}
		return s.requestForRun(ctx, tx, run)
	})
	return run, err
}

// FinishDueRuns は、期限を過ぎた製造を完成させて入庫を依頼し、その件数を返す。
// 停止中に期限を過ぎたものも、次に呼ばれたときに処理する。
func (s *Service) FinishDueRuns(ctx context.Context) (count int, err error) {
	for {
		var finished int
		err := s.store.InTx(ctx, func(tx Tx) error {
			now := s.calendar.At(s.now())
			runs, err := tx.LockDueRuns(ctx, now, batchLimit)
			if err != nil {
				return err
			}
			for _, run := range runs {
				if err := run.Finish(now); err != nil {
					return err
				}
				if err := s.saveAndRequestRun(ctx, tx, run); err != nil {
					return err
				}
			}
			finished = len(runs)
			return nil
		})
		if err != nil {
			return count, err
		}
		count += finished
		if finished < batchLimit {
			return count, nil
		}
	}
}

// ResendStalled は、結果が届かない依頼を同じIDで再送し、その件数を返す。
func (s *Service) ResendStalled(ctx context.Context) (count int, err error) {
	before := s.now().Add(-StalledAfter)
	err = s.store.InTx(ctx, func(tx Tx) error {
		workshops, err := tx.LockStalledWorkshops(ctx, before, batchLimit)
		if err != nil {
			return err
		}
		for _, workshop := range workshops {
			if err := tx.SaveWorkshop(ctx, workshop, s.now()); err != nil {
				return err
			}
			if err := s.requestForWorkshop(ctx, tx, workshop); err != nil {
				return err
			}
		}
		count = len(workshops)
		return nil
	})
	if err != nil {
		return 0, err
	}
	err = s.store.InTx(ctx, func(tx Tx) error {
		runs, err := tx.LockStalledRuns(ctx, before, batchLimit)
		if err != nil {
			return err
		}
		for _, run := range runs {
			if err := s.saveAndRequestRun(ctx, tx, run); err != nil {
				return err
			}
		}
		count += len(runs)
		return nil
	})
	return count, err
}

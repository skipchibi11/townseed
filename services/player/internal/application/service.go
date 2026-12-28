// Package application はPlayerサービスのユースケースを提供する。
package application

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/townseed/townseed/services/player/internal/domain"
)

// Clock は現在時刻を返す。
type Clock func() time.Time

type Store interface {
	InTx(ctx context.Context, fn func(Tx) error) error
	// FindPlayer は未登録ならnilを返す。
	FindPlayer(ctx context.Context, id domain.PlayerID) (*domain.Player, error)
}

type Tx interface {
	// AddPlayer は、同じIDが登録済みならfalseを返す。
	AddPlayer(ctx context.Context, player domain.Player) (bool, error)
	// TakePlace は街の定員を1つ使う。満員ならErrTownFullを返す。
	TakePlace(ctx context.Context) error
	// RaiseCapacity は、街の定員がplacesより少なければ引き上げる。
	RaiseCapacity(ctx context.Context, places int64) error
	AppendEvent(ctx context.Context, event Event) error
}

type Service struct {
	store Store
	now   Clock
}

func NewService(store Store, now Clock) *Service { return &Service{store, now} }

func (s *Service) FindPlayer(ctx context.Context, id domain.PlayerID) (*domain.Player, error) {
	return s.store.FindPlayer(ctx, id)
}

type registeredData struct {
	PlayerID domain.PlayerID `json:"playerId"`
}

type townExpandedData struct {
	StarterParcels int64 `json:"starterParcels"`
}

// HandleEvent は他サービスのイベントを処理する。関係のない種類は無視する。
// 定員は、初期区画が増えた後にだけ増やす。合計は減らないため、重複や順序の入れ替わりがあっても結果は変わらない。
func (s *Service) HandleEvent(ctx context.Context, event InboundEvent) error {
	if event.Type != "land.town_expanded.v1" {
		return nil
	}
	var data townExpandedData
	if err := json.Unmarshal(event.Data, &data); err != nil {
		return err
	}
	if data.StarterParcels < 1 {
		return errors.New("starterParcels must be positive")
	}
	return s.store.InTx(ctx, func(tx Tx) error { return tx.RaiseCapacity(ctx, data.StarterParcels) })
}

// Register はプレイヤーを登録する。登録済みなら最初の内容とfalseを返す。
func (s *Service) Register(ctx context.Context, id domain.PlayerID, displayName string) (*domain.Player, bool, error) {
	player, err := domain.NewPlayer(id, displayName, s.now())
	if err != nil {
		return nil, false, err
	}
	created := false
	err = s.store.InTx(ctx, func(tx Tx) error {
		added, err := tx.AddPlayer(ctx, player)
		if err != nil || !added {
			return err
		}
		if err := tx.TakePlace(ctx); err != nil {
			return err
		}
		created = true
		return tx.AppendEvent(ctx, newEvent(ctx, s.now(), "player.registered.v1", string(id), registeredData{id}))
	})
	if err != nil {
		return nil, false, err
	}
	if !created {
		existing, err := s.store.FindPlayer(ctx, id)
		return existing, false, err
	}
	return &player, true, nil
}

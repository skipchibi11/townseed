// Package application はPlayerサービスのユースケースを提供する。
package application

import (
	"context"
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

package persistence

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/townseed/townseed/services/player/internal/domain"
)

func (s *Store) FindPlayer(ctx context.Context, id domain.PlayerID) (*domain.Player, error) {
	player := domain.Player{ID: id}
	err := s.pool.QueryRow(ctx, "SELECT display_name, created_at FROM players WHERE id = $1", id).
		Scan(&player.DisplayName, &player.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &player, nil
}

func (t transaction) AddPlayer(ctx context.Context, player domain.Player) (bool, error) {
	tag, err := t.tx.Exec(ctx, "INSERT INTO players (id, display_name, created_at) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING",
		player.ID, player.DisplayName, player.CreatedAt)
	return tag.RowsAffected() == 1, err
}

func (t transaction) TakePlace(ctx context.Context) error {
	tag, err := t.tx.Exec(ctx, "UPDATE town_capacity SET registered = registered + 1 WHERE registered < max_players")
	if err == nil && tag.RowsAffected() == 0 {
		return domain.ErrTownFull
	}
	return err
}

func (t transaction) RaiseCapacity(ctx context.Context, places int64) error {
	_, err := t.tx.Exec(ctx, "UPDATE town_capacity SET max_players = $1 WHERE max_players < $1", places)
	return err
}

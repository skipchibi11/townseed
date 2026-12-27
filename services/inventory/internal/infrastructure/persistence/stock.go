package persistence

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/townseed/townseed/services/inventory/internal/application"
	"github.com/townseed/townseed/services/inventory/internal/domain"
)

func (s *Store) ListStocks(ctx context.Context, owner domain.PlayerID) ([]domain.Stock, error) {
	rows, err := s.pool.Query(ctx, "SELECT player_id, item_id, on_hand, reserved FROM stocks WHERE player_id = $1 AND on_hand > 0 ORDER BY item_id", owner)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[domain.Stock])
}

func (t transaction) AddStarterGrant(ctx context.Context, player domain.PlayerID) (bool, error) {
	tag, err := t.tx.Exec(ctx, "INSERT INTO starter_grants (player_id) VALUES ($1) ON CONFLICT DO NOTHING", player)
	return tag.RowsAffected() == 1, err
}

func (t transaction) LockStock(ctx context.Context, owner domain.PlayerID, item domain.ItemID) (domain.Stock, error) {
	stock := domain.Stock{Owner: owner, Item: item}
	if _, err := t.tx.Exec(ctx, "INSERT INTO stocks (player_id, item_id) VALUES ($1, $2) ON CONFLICT DO NOTHING", owner, item); err != nil {
		return stock, err
	}
	err := t.tx.QueryRow(ctx, "SELECT on_hand, reserved FROM stocks WHERE player_id = $1 AND item_id = $2 FOR UPDATE", owner, item).Scan(&stock.OnHand, &stock.Reserved)
	return stock, err
}

func (t transaction) SaveStock(ctx context.Context, stock domain.Stock, movement application.Movement) error {
	if _, err := t.tx.Exec(ctx, "UPDATE stocks SET on_hand = $3, reserved = $4 WHERE player_id = $1 AND item_id = $2", stock.Owner, stock.Item, stock.OnHand, stock.Reserved); err != nil {
		return err
	}
	_, err := t.tx.Exec(ctx, `INSERT INTO stock_movements (player_id, item_id, quantity, reason, event_id, occurred_at)
		VALUES ($1, $2, $3, $4, $5, $6)`,
		stock.Owner, stock.Item, movement.Quantity, movement.Reason, movement.EventID, movement.OccurredAt)
	return err
}

func (t transaction) SaveReserved(ctx context.Context, stock domain.Stock) error {
	_, err := t.tx.Exec(ctx, "UPDATE stocks SET reserved = $3 WHERE player_id = $1 AND item_id = $2", stock.Owner, stock.Item, stock.Reserved)
	return err
}

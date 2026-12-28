package persistence

import (
	"context"
	"encoding/json"

	"github.com/jackc/pgx/v5"

	"github.com/townseed/townseed/services/population/internal/application"
)

// OutboxMessage は送信待ちのイベント。
type OutboxMessage struct {
	ID          int64
	AggregateID string
	EventType   string
	Envelope    []byte
}

func (t transaction) AppendEvent(ctx context.Context, event application.Event) error {
	envelope, err := json.Marshal(event)
	if err != nil {
		return err
	}
	_, err = t.tx.Exec(ctx, "INSERT INTO outbox (aggregate_id, envelope) VALUES ($1, $2)", event.AggregateID, envelope)
	return err
}

// DrainOutbox は送信待ちのイベントを古い順にpublishへ渡し、送信できたものを削除する。
// publishは送信できたメッセージのIDを返す。削除前に停止すると同じイベントを再送する。
func (s *Store) DrainOutbox(ctx context.Context, publish func(context.Context, []OutboxMessage) ([]int64, error)) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		// 順序を保つため、複数起動していても送信するのは1つだけにする
		var acquired bool
		if err := tx.QueryRow(ctx, "SELECT pg_try_advisory_xact_lock(hashtext('outbox'))").Scan(&acquired); err != nil || !acquired {
			return err
		}
		rows, err := tx.Query(ctx, "SELECT id, aggregate_id, envelope->>'eventType', envelope FROM outbox ORDER BY id LIMIT 100")
		if err != nil {
			return err
		}
		messages, err := pgx.CollectRows(rows, pgx.RowToStructByPos[OutboxMessage])
		if err != nil || len(messages) == 0 {
			return err
		}
		sent, publishErr := publish(ctx, messages)
		if _, err := tx.Exec(ctx, "DELETE FROM outbox WHERE id = ANY($1)", sent); err != nil {
			return err
		}
		if publishErr != nil {
			// 送信できた分の削除は確定させ、残りは次回に再送する
			if err := tx.Commit(ctx); err != nil {
				return err
			}
			return publishErr
		}
		return nil
	})
}

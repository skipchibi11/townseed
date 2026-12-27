package persistence

import "context"

// MarkProcessed はイベントを処理済みとして記録する。すでに処理済みならfalseを返す。
func (t transaction) MarkProcessed(ctx context.Context, eventID string) (bool, error) {
	tag, err := t.tx.Exec(ctx, "INSERT INTO processed_events (event_id) VALUES ($1) ON CONFLICT DO NOTHING", eventID)
	return tag.RowsAffected() == 1, err
}

// Package messaging はPub/Subとの送受信を扱う。
package messaging

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"cloud.google.com/go/pubsub/v2"

	"github.com/townseed/townseed/services/inventory/internal/infrastructure/persistence"
)

const topicID = "inventory-events"

// RunRelay は、ctxが終わるまでOutboxのイベントをPub/Subへ送り続ける。
func RunRelay(ctx context.Context, client *pubsub.Client, store *persistence.Store, logger *slog.Logger) {
	publisher := client.Publisher(topicID)
	publisher.EnableMessageOrdering = true
	defer publisher.Stop()

	publish := func(ctx context.Context, messages []persistence.OutboxMessage) ([]int64, error) {
		ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		results := make([]*pubsub.PublishResult, len(messages))
		for i, message := range messages {
			results[i] = publisher.Publish(ctx, &pubsub.Message{Data: message.Envelope, OrderingKey: message.AggregateID})
		}
		var sent []int64
		var errs []error
		for i, result := range results {
			if _, err := result.Get(ctx); err != nil {
				errs = append(errs, err)
				// 失敗したキーは送信が止まるため、次回の再送に備えて再開する
				publisher.ResumePublish(messages[i].AggregateID)
				continue
			}
			sent = append(sent, messages[i].ID)
		}
		return sent, errors.Join(errs...)
	}

	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := store.DrainOutbox(ctx, publish); err != nil && ctx.Err() == nil {
				logger.Error("outbox relay failed", "error", err)
			}
		}
	}
}

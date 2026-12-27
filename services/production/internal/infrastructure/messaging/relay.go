// Package messaging はPub/Subとの送受信を扱う。
package messaging

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"cloud.google.com/go/pubsub/v2"

	"github.com/townseed/townseed/services/production/internal/infrastructure/persistence"
)

const service = "production"

// topicFor は送信先を返す。自分のイベントは <自分>-events、ほかのサービスへの依頼は <相手>-commands へ送る。
func topicFor(eventType string) string {
	owner, _, _ := strings.Cut(eventType, ".")
	if owner == service {
		return owner + "-events"
	}
	return owner + "-commands"
}

// RunRelay は、ctxが終わるまでOutboxのイベントをPub/Subへ送り続ける。
func RunRelay(ctx context.Context, client *pubsub.Client, store *persistence.Store, logger *slog.Logger) {
	publishers := map[string]*pubsub.Publisher{}
	defer func() {
		for _, publisher := range publishers {
			publisher.Stop()
		}
	}()
	publisherFor := func(eventType string) *pubsub.Publisher {
		topic := topicFor(eventType)
		if publishers[topic] == nil {
			publishers[topic] = client.Publisher(topic)
			publishers[topic].EnableMessageOrdering = true
		}
		return publishers[topic]
	}

	publish := func(ctx context.Context, messages []persistence.OutboxMessage) ([]int64, error) {
		ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		results := make([]*pubsub.PublishResult, len(messages))
		for i, message := range messages {
			results[i] = publisherFor(message.EventType).Publish(ctx, &pubsub.Message{Data: message.Envelope, OrderingKey: message.AggregateID})
		}
		var sent []int64
		var errs []error
		for i, result := range results {
			if _, err := result.Get(ctx); err != nil {
				errs = append(errs, err)
				// 失敗したキーは送信が止まるため、次回の再送に備えて再開する
				publisherFor(messages[i].EventType).ResumePublish(messages[i].AggregateID)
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

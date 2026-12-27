package messaging

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"cloud.google.com/go/pubsub/v2"

	"github.com/townseed/townseed/services/production/internal/application"
)

// RunSubscriber は、ctxが終わるまでイベントを受信してhandleに渡す。
// handleが失敗したイベントは再配信され、上限を超えるとデッドレターへ移る。
func RunSubscriber(ctx context.Context, client *pubsub.Client, subscriptionID string, handle func(context.Context, application.InboundEvent) error, logger *slog.Logger) {
	logger = logger.With("subscription", subscriptionID)
	receive := func(ctx context.Context, message *pubsub.Message) {
		var event application.InboundEvent
		if err := json.Unmarshal(message.Data, &event); err != nil {
			logger.Error("event is malformed", "messageId", message.ID, "error", err)
			message.Nack()
			return
		}
		if err := handle(application.WithCorrelationID(ctx, event.CorrelationID), event); err != nil {
			logger.Error("event handling failed", "eventId", event.ID, "eventType", event.Type, "correlationId", event.CorrelationID, "error", err)
			message.Nack()
			return
		}
		message.Ack()
	}
	for ctx.Err() == nil {
		if err := client.Subscriber(subscriptionID).Receive(ctx, receive); err != nil && ctx.Err() == nil {
			logger.Error("subscription stopped; retrying", "error", err)
			select {
			case <-ctx.Done():
			case <-time.After(time.Second):
			}
		}
	}
}

package application

import (
	"context"
	"encoding/json"
	"time"
	"uuid"
)

// Event は他サービスへ通知する出来事。形式は contracts/events/README.md を参照。
type Event struct {
	ID            string    `json:"eventId"`
	Type          string    `json:"eventType"`
	OccurredAt    time.Time `json:"occurredAt"`
	AggregateID   string    `json:"aggregateId"`
	CorrelationID string    `json:"correlationId"`
	Data          any       `json:"data"`
}

// InboundEvent は他サービスから届いた出来事。
type InboundEvent struct {
	ID            string          `json:"eventId"`
	Type          string          `json:"eventType"`
	CorrelationID string          `json:"correlationId"`
	Data          json.RawMessage `json:"data"`
}

type correlationKey struct{}

// WithCorrelationID は、一連の処理を追跡するIDをcontextに持たせる。
func WithCorrelationID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, correlationKey{}, id)
}

func newEvent(ctx context.Context, now time.Time, eventType, aggregateID string, data any) Event {
	correlationID, _ := ctx.Value(correlationKey{}).(string)
	if correlationID == "" {
		correlationID = uuid.NewV7().String()
	}
	return Event{
		ID:            uuid.NewV7().String(),
		Type:          eventType,
		OccurredAt:    now.UTC(),
		AggregateID:   aggregateID,
		CorrelationID: correlationID,
		Data:          data,
	}
}

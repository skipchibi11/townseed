package application

import (
	"context"
	"encoding/json"
)

// InboundEvent は他サービスから届いた出来事。形式は contracts/events/README.md を参照。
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

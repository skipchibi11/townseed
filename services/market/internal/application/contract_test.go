package application

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

// 送受信するデータの形が contracts/events の例と完全に一致することを確認する。
func TestEventContracts(t *testing.T) {
	for name, newData := range map[string]func() any{
		"wallet/hold_requested":           func() any { return &holdRequestedData{} },
		"wallet/settlement_requested":     func() any { return &holdData{} },
		"wallet/release_requested":        func() any { return &holdData{} },
		"wallet/hold_placed":              func() any { return &holdData{} },
		"wallet/hold_rejected":            func() any { return &holdRejectedData{} },
		"wallet/hold_settled":             func() any { return &holdData{} },
		"wallet/hold_released":            func() any { return &holdData{} },
		"inventory/reservation_requested": func() any { return &reservationRequestedData{} },
		"inventory/release_requested":     func() any { return &reservationData{} },
		"inventory/reservation_placed":    func() any { return &reservationData{} },
		"inventory/reservation_rejected":  func() any { return &reservationRejectedData{} },
		"inventory/reservation_released":  func() any { return &reservationData{} },
		"inventory/transfer_requested":    func() any { return &transferRequestedData{} },
		"inventory/transfer_completed":    func() any { return &transferData{} },
		"inventory/transfer_rejected":     func() any { return &transferRejectedData{} },
	} {
		t.Run(name, func(t *testing.T) {
			file, err := os.ReadFile("../../../../contracts/events/" + name + ".v1.schema.json")
			if err != nil {
				t.Fatal(err)
			}
			var schema struct{ Examples []InboundEvent }
			if err := json.Unmarshal(file, &schema); err != nil || len(schema.Examples) == 0 {
				t.Fatalf("schema has no examples: %v", err)
			}
			for _, example := range schema.Examples {
				if bytes.Contains(example.Data, []byte(`"payer":`)) {
					continue // Marketで支払うのはプレイヤーだけ
				}
				if bytes.Contains(example.Data, []byte(`"kind": "operator"`)) {
					continue // Marketが依頼するのはプレイヤーへの支払いだけ
				}
				data := newData()
				decoder := json.NewDecoder(bytes.NewReader(example.Data))
				decoder.DisallowUnknownFields()
				if err := decoder.Decode(data); err != nil {
					t.Fatal(err)
				}
				encoded, err := json.Marshal(data)
				if err != nil {
					t.Fatal(err)
				}
				var got, want any
				_ = json.Unmarshal(encoded, &got)
				_ = json.Unmarshal(example.Data, &want)
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("got %v, want %v", got, want)
				}
			}
		})
	}
}

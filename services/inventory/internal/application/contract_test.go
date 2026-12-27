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
	for name, data := range map[string]any{
		"player/registered":       &registeredData{},
		"farm/planting_requested": &plantingRequestedData{},
		"farm/crop_harvested":     &cropHarvestedData{},
		"inventory/seed_consumed": &seedResultData{},
		"inventory/seed_rejected": &seedResultData{},

		"inventory/reservation_requested": &reservationRequestedData{},
		"inventory/transfer_requested":    &transferRequestedData{},
		"inventory/release_requested":     &reservationData{},
		"inventory/reservation_placed":    &reservationData{},
		"inventory/reservation_rejected":  &reservationRejectedData{},
		"inventory/reservation_released":  &reservationData{},
		"inventory/transfer_completed":    &transferData{},
		"inventory/transfer_rejected":     &transferRejectedData{},

		"inventory/issue_requested":   &issueRequestedData{},
		"inventory/issue_completed":   &issueData{},
		"inventory/issue_rejected":    &issueRejectedData{},
		"inventory/receipt_requested": &receiptRequestedData{},
		"inventory/receipt_completed": &receiptData{},

		"inventory/reserved_issue_requested": &reservedIssueRequestedData{},
		"inventory/reserved_issue_completed": &reservedIssueData{},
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
			decoder := json.NewDecoder(bytes.NewReader(schema.Examples[0].Data))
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
			_ = json.Unmarshal(schema.Examples[0].Data, &want)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("got %v, want %v", got, want)
			}
		})
	}
}

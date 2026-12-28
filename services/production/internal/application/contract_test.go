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
		"land/parcel_owner_changed":   func() any { return &parcelOwnerChangedData{} },
		"land/transfer_requested":     func() any { return &transferData{} },
		"land/transfer_cancelled":     func() any { return &transferData{} },
		"production/transfer_checked": func() any { return &transferCheckedData{} },
		"wallet/hold_requested":       func() any { return &holdRequestedData{} },
		"wallet/settlement_requested": func() any { return &holdData{} },
		"wallet/hold_placed":          func() any { return &holdData{} },
		"wallet/hold_rejected":        func() any { return &holdRejectedData{} },
		"wallet/hold_settled":         func() any { return &holdData{} },
		"inventory/issue_requested":   func() any { return &issueRequestedData{} },
		"inventory/issue_completed":   func() any { return &issueData{} },
		"inventory/issue_rejected":    func() any { return &issueRejectedData{} },
		"inventory/receipt_requested": func() any { return &receiptRequestedData{} },
		"inventory/receipt_completed": func() any { return &receiptData{} },
		"production/workshop_updated": func() any { return &WorkshopView{} },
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
				if bytes.Contains(example.Data, []byte(`"kind": "player"`)) {
					continue // Productionが依頼するのは運営への支払いだけ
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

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
		"land/parcel_owner_changed":          func() any { return &parcelOwnerChangedData{} },
		"land/reference_prices_updated":      func() any { return &referencePricesUpdatedData{} },
		"land/transfer_requested":            func() any { return &transferData{} },
		"land/transfer_cancelled":            func() any { return &transferData{} },
		"shop/transfer_checked":              func() any { return &transferCheckedData{} },
		"wallet/hold_requested":              func() any { return &holdRequestedData{} },
		"wallet/settlement_requested":        func() any { return &holdData{} },
		"wallet/hold_placed":                 func() any { return &holdData{} },
		"wallet/hold_rejected":               func() any { return &holdRejectedData{} },
		"wallet/hold_settled":                func() any { return &holdData{} },
		"inventory/reservation_requested":    func() any { return &reservationRequestedData{} },
		"inventory/reservation_placed":       func() any { return &reservationData{} },
		"inventory/reservation_rejected":     func() any { return &reservationRejectedData{} },
		"inventory/release_requested":        func() any { return &reservationData{} },
		"inventory/reservation_released":     func() any { return &reservationData{} },
		"inventory/reserved_issue_requested": func() any { return &reservedIssueRequestedData{} },
		"inventory/reserved_issue_completed": func() any { return &reservedIssueData{} },
		"shop/purchase_requested":            func() any { return &purchaseRequestedData{} },
		"shop/purchase_completed":            func() any { return &purchaseCompletedData{} },
		"shop/shop_updated":                  func() any { return &ShopView{} },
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

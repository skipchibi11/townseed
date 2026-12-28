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
		"player/registered":             func() any { return &registeredData{} },
		"land/parcel_owner_changed":     func() any { return &parcelOwnerChangedData{} },
		"land/reference_prices_updated": func() any { return &referencePricesUpdatedData{} },
		"town/landscape_updated":        func() any { return &landscapeUpdatedData{} },
		"land/town_expanded":            func() any { return &townExpandedData{} },
		"wallet/hold_requested":         func() any { return &holdRequestedData{} },
		"wallet/settlement_requested":   func() any { return &holdData{} },
		"wallet/hold_placed":            func() any { return &holdData{} },
		"wallet/hold_rejected":          func() any { return &holdRejectedData{} },
		"wallet/hold_settled":           func() any { return &holdData{} },
		"wallet/payout_requested":       func() any { return &payoutRequestedData{} },
		"wallet/payout_completed":       func() any { return &payoutData{} },
		"land/transfer_requested":       func() any { return &transferData{} },
		"land/transfer_cancelled":       func() any { return &transferData{} },
		"farm/transfer_checked":         func() any { return &transferCheckedData{} },
		"production/transfer_checked":   func() any { return &transferCheckedData{} },
		"shop/transfer_checked":         func() any { return &transferCheckedData{} },
		"building/transfer_checked":     func() any { return &transferCheckedData{} },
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
				if bytes.Contains(example.Data, []byte(`"payer"`)) {
					continue // 住民の支払いは依頼しない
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

// 設備の様子は、地価の計算に使う項目だけを読む。
func TestFacilityContracts(t *testing.T) {
	for _, name := range []string{"production/workshop_updated", "shop/shop_updated"} {
		file, err := os.ReadFile("../../../../contracts/events/" + name + ".v1.schema.json")
		if err != nil {
			t.Fatal(err)
		}
		var schema struct{ Examples []InboundEvent }
		if err := json.Unmarshal(file, &schema); err != nil || len(schema.Examples) == 0 {
			t.Fatalf("schema has no examples: %v", err)
		}
		for _, example := range schema.Examples {
			var got facilityUpdatedData
			var want map[string]any
			if err := json.Unmarshal(example.Data, &got); err != nil {
				t.Fatal(err)
			}
			_ = json.Unmarshal(example.Data, &want)
			removed, _ := want["removed"].(bool)
			if string(got.ParcelID) != want["parcelId"] || got.Removed != removed || float64(got.Version) != want["version"] {
				t.Errorf("%s: got %+v, want %v", name, got, want)
			}
		}
	}
}

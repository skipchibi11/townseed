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
		"population/population_updated": func() any { return &populationUpdatedData{} },
		"land/parcel_owner_changed":     func() any { return &parcelOwnerChangedData{} },
		"building/house_updated":        func() any { return &houseUpdatedData{} },
		"building/rent_requested":       func() any { return &rentRequestedData{} },
		"building/rent_completed":       func() any { return &rentCompletedData{} },
		"shop/purchase_requested":       func() any { return &purchaseRequestedData{} },
		"shop/purchase_completed":       func() any { return &purchaseCompletedData{} },
		"wallet/allowance_requested":    func() any { return &allowanceRequestedData{} },
		"wallet/allowance_completed":    func() any { return &allowanceCompletedData{} },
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

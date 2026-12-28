package application

import (
	"context"
	"encoding/json"
	"os"
	"reflect"
	"testing"
	"time"
)

type recorder struct {
	got   any
	event Event
}

func (r *recorder) SaveField(_ context.Context, f Field) error       { r.got = f; return nil }
func (r *recorder) SaveWorkshop(_ context.Context, w Workshop) error { r.got = w; return nil }
func (r *recorder) SaveShop(_ context.Context, s Shop) error         { r.got = s; return nil }
func (r *recorder) SaveHouse(_ context.Context, h House) error       { r.got = h; return nil }
func (r *recorder) SavePopulation(_ context.Context, p Population, e Event) error {
	r.got, r.event = p, e
	return nil
}
func (r *recorder) Scenery(context.Context) (Scenery, error) { return Scenery{}, nil }

// contracts/events の例を受け取ると、設備のID以外のすべての項目を保存することを確認する。
func TestEventContracts(t *testing.T) {
	for name, id := range map[string]string{
		"farm/field_updated":            "fieldId",
		"production/workshop_updated":   "workshopId",
		"shop/shop_updated":             "shopId",
		"building/house_updated":        "houseId",
		"population/population_updated": "",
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
				store := &recorder{}
				if err := NewService(store, time.Now).HandleEvent(t.Context(), example); err != nil {
					t.Fatal(err)
				}
				encoded, err := json.Marshal(store.got)
				if err != nil {
					t.Fatal(err)
				}
				var got, want map[string]any
				_ = json.Unmarshal(encoded, &got)
				_ = json.Unmarshal(example.Data, &want)
				delete(want, id)
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("got %v, want %v", got, want)
				}
			}
		})
	}
}

func TestHandleEventRejectsBrokenData(t *testing.T) {
	store := &recorder{}
	for _, data := range []string{`{"parcelId":1}`, `{"parcelId":"p","working":true}`} {
		if err := NewService(store, time.Now).HandleEvent(t.Context(), InboundEvent{Type: "production.workshop_updated.v1", Data: []byte(data)}); err == nil {
			t.Errorf("%s was accepted", data)
		}
	}
	if err := NewService(store, time.Now).HandleEvent(t.Context(), InboundEvent{Type: "farm.crop_harvested.v1", Data: []byte(`{}`)}); err != nil || store.got != nil {
		t.Fatalf("unrelated event: err = %v, saved = %v", err, store.got)
	}
}

// 送る通知の形が、contracts/events の例と一致することを確認する。
func TestLandscapeContract(t *testing.T) {
	file, err := os.ReadFile("../../../../contracts/events/town/landscape_updated.v1.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	var schema struct{ Examples []InboundEvent }
	if err := json.Unmarshal(file, &schema); err != nil || len(schema.Examples) == 0 {
		t.Fatalf("schema has no examples: %v", err)
	}
	store := &recorder{}
	event := InboundEvent{Type: "population.population_updated.v1", Data: []byte(`{"population":52,"version":31}`)}
	if err := NewService(store, time.Now).HandleEvent(t.Context(), event); err != nil {
		t.Fatal(err)
	}
	encoded, _ := json.Marshal(store.event.Data)
	var got, want any
	_ = json.Unmarshal(encoded, &got)
	_ = json.Unmarshal(schema.Examples[0].Data, &want)
	if store.event.Type != schema.Examples[0].Type || store.event.AggregateID != "town" || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %s %v, want %v", store.event.Type, got, want)
	}
}

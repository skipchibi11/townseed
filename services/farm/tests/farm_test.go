//go:build integration

package tests

import (
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/townseed/townseed/services/farm/internal/application"
	"github.com/townseed/townseed/services/farm/internal/domain"
	"github.com/townseed/townseed/services/farm/internal/infrastructure/persistence"
	httpapi "github.com/townseed/townseed/services/farm/internal/presentation/http"
)

func TestFarming(t *testing.T) {
	pool := openDatabase(t, "plantings, fields, parcels, outbox, processed_events")
	epoch := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)
	now := epoch
	service := application.NewService(persistence.NewStore(pool), func() time.Time { return now }, domain.Calendar{Epoch: epoch, Rate: 24})
	handler := httpapi.NewHandler(service, pool, authenticate, slog.New(slog.DiscardHandler))
	send := func(eventType, format string, args ...any) {
		t.Helper()
		event := application.InboundEvent{ID: uuid.New().String(), Type: eventType, Data: fmt.Appendf(nil, format, args...)}
		for range 2 { // 常に重複配信する
			if err := service.HandleEvent(t.Context(), event); err != nil {
				t.Fatal(err)
			}
		}
	}
	expect := func(player, method, path, body string, want int, headers ...string) map[string]any {
		t.Helper()
		code, response := call(t, handler, player, method, path, body, headers...)
		if code != want {
			t.Fatalf("%s %s as %s = %d %v, want %d", method, path, player, code, response, want)
		}
		return response
	}
	events := func(eventType string) int {
		t.Helper()
		return count(t, pool, "SELECT count(*) FROM outbox WHERE envelope->>'eventType' = $1", eventType)
	}
	key := func() string { return uuid.New().String() }

	parcel := uuid.New().String()
	create := fmt.Sprintf(`{"parcelId":%q}`, parcel)
	expect("alice", "POST", "/v1/fields", create, http.StatusNotFound)
	send("land.parcel_owner_changed.v1", `{"parcelId":%q,"ownerId":"alice","version":2}`, parcel)
	// 遅れて届いた古い通知で上書きしない
	send("land.parcel_owner_changed.v1", `{"parcelId":%q,"ownerId":"bob","version":1}`, parcel)

	expect("bob", "POST", "/v1/fields", create, http.StatusForbidden)
	field := expect("alice", "POST", "/v1/fields", create, http.StatusCreated)["id"].(string)
	if again := expect("alice", "POST", "/v1/fields", create, http.StatusOK)["id"]; again != field {
		t.Fatalf("second field %v differs from %v", again, field)
	}

	// 商工業地には畑を作れない。遅れて届いた古い通知でも農地に戻らない
	shop := uuid.New().String()
	send("land.parcel_owner_changed.v1", `{"parcelId":%q,"ownerId":"alice","use":"business","version":2}`, shop)
	send("land.parcel_owner_changed.v1", `{"parcelId":%q,"ownerId":"alice","use":"farmland","version":1}`, shop)
	expect("alice", "POST", "/v1/fields", fmt.Sprintf(`{"parcelId":%q}`, shop), http.StatusConflict)
	expect("bob", "POST", "/v1/fields", fmt.Sprintf(`{"parcelId":%q}`, shop), http.StatusForbidden)
	bought := uuid.New().String()
	send("land.parcel_owner_changed.v1", `{"parcelId":%q,"ownerId":"carol","use":"farmland","version":1}`, bought)
	expect("carol", "POST", "/v1/fields", fmt.Sprintf(`{"parcelId":%q}`, bought), http.StatusCreated)

	plantings := "/v1/fields/" + field + "/plantings"
	wheat := `{"crop":"wheat"}`
	expect("bob", "POST", plantings, wheat, http.StatusForbidden, "Idempotency-Key", key())
	expect("alice", "POST", plantings, wheat, http.StatusBadRequest)
	expect("alice", "POST", plantings, `{"crop":"gold"}`, http.StatusUnprocessableEntity, "Idempotency-Key", key())

	// 種がなければ取り消され、畑は空く
	rejected := expect("alice", "POST", plantings, wheat, http.StatusAccepted, "Idempotency-Key", key())["id"]
	send("inventory.seed_rejected.v1", `{"plantingId":%q}`, rejected)

	// 同じ要求を同時に送っても栽培は1つ
	sameKey := key()
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			if code, body := call(t, handler, "alice", "POST", plantings, wheat, "Idempotency-Key", sameKey); code != http.StatusAccepted {
				t.Errorf("got %d %v", code, body)
			}
		})
	}
	wg.Wait()
	if n := events("farm.planting_requested.v1"); n != 2 {
		t.Fatalf("planting requests = %d, want 2", n)
	}
	expect("alice", "POST", plantings, `{"crop":"carrot"}`, http.StatusUnprocessableEntity, "Idempotency-Key", sameKey)
	expect("alice", "POST", plantings, wheat, http.StatusConflict, "Idempotency-Key", key())

	planting := expect("alice", "POST", plantings, wheat, http.StatusAccepted, "Idempotency-Key", sameKey)["id"].(string)
	harvest := "/v1/plantings/" + planting + "/harvest"
	expect("alice", "POST", harvest, "", http.StatusConflict)
	send("inventory.seed_consumed.v1", `{"plantingId":%q}`, planting)

	// 小麦はゲーム内の5日、現実の5時間で成熟する
	now = epoch.Add(3*time.Hour - time.Second)
	expect("alice", "POST", harvest, "", http.StatusConflict)
	now = epoch.Add(3 * time.Hour)
	expect("bob", "POST", harvest, "", http.StatusForbidden)
	for range 10 {
		wg.Go(func() {
			if code, body := call(t, handler, "alice", "POST", harvest, ""); code != http.StatusOK {
				t.Errorf("got %d %v", code, body)
			}
		})
	}
	wg.Wait()
	if n := events("farm.crop_harvested.v1"); n != 1 {
		t.Fatalf("harvest events = %d, want 1", n)
	}

	fields := expect("alice", "GET", "/v1/fields", "", http.StatusOK)["fields"].([]any)
	if len(fields) != 1 || fields[0].(map[string]any)["planting"] != nil {
		t.Fatalf("fields = %v", fields)
	}
	if fields := expect("bob", "GET", "/v1/fields", "", http.StatusOK)["fields"].([]any); len(fields) != 0 {
		t.Fatalf("bob sees %v", fields)
	}
	expect("alice", "POST", "/v1/fields/not-a-uuid/plantings", wheat, http.StatusNotFound, "Idempotency-Key", key())
}

//go:build integration

package tests

import (
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/townseed/townseed/services/farm/internal/application"
	"github.com/townseed/townseed/services/farm/internal/domain"
	"github.com/townseed/townseed/services/farm/internal/infrastructure/persistence"
	httpapi "github.com/townseed/townseed/services/farm/internal/presentation/http"
)

// 売買の間は区画を止め、使用中なら断る。空の畑は新しい所有者へ渡り、所有者がいなくなれば撤去する。
func TestTransfer(t *testing.T) {
	pool := openDatabase(t, "plantings, fields, parcels, outbox, processed_events")
	epoch := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)
	now := epoch
	service := application.NewService(persistence.NewStore(pool), func() time.Time { return now }, domain.Calendar{Epoch: epoch, Rate: 24})
	handler := httpapi.NewHandler(service, pool, authenticate, slog.New(slog.DiscardHandler))
	parcel := uuid.New().String()
	event := func(eventType, format string, args ...any) application.InboundEvent {
		return application.InboundEvent{ID: uuid.New().String(), Type: eventType + ".v1", Data: fmt.Appendf(nil, format, args...)}
	}
	send := func(e application.InboundEvent) {
		t.Helper()
		for range 2 { // 常に重複配信する
			if err := service.HandleEvent(t.Context(), e); err != nil {
				t.Fatal(err)
			}
		}
	}
	owner := func(player string, version int) {
		t.Helper()
		send(event("land.parcel_owner_changed", `{"parcelId":%q,"ownerId":%s,"use":%s,"version":%d}`, parcel, player, map[bool]string{true: "null", false: `"farmland"`}[player == "null"], version))
	}
	transfer := func(name, purchase string, version int) {
		t.Helper()
		send(event("land.transfer_"+name, `{"purchaseId":%q,"parcelId":%q,"version":%d}`, purchase, parcel, version))
	}
	answers := func(purchase string, inUse bool, want int) {
		t.Helper()
		if n := count(t, pool, `SELECT count(*) FROM outbox WHERE aggregate_id = $1 AND envelope->>'eventType' = 'farm.transfer_checked.v1'
			AND envelope->'data' = jsonb_build_object('purchaseId', $2::text, 'parcelId', $1::text, 'inUse', $3::boolean)`, parcel, purchase, inUse); n != want {
			t.Fatalf("answers with inUse %t = %d, want %d", inUse, n, want)
		}
	}
	post := func(player, path, body string, status int, want string) string {
		t.Helper()
		code, response := call(t, handler, player, "POST", path, body, "Idempotency-Key", uuid.New().String())
		failure, _ := response["error"].(map[string]any)
		if got, _ := failure["code"].(string); code != status || got != want {
			t.Fatalf("%s as %s = %d %v, want %d %s", path, player, code, response, status, want)
		}
		id, _ := response["id"].(string)
		return id
	}
	create := fmt.Sprintf(`{"parcelId":%q}`, parcel)
	fields := func(player string) int {
		t.Helper()
		_, body := call(t, handler, player, "GET", "/v1/fields", "")
		return len(body["fields"].([]any))
	}

	owner(`"alice"`, 1)
	transfer("requested", uuid.New().String(), 2) // 畑がなくても止める
	post("alice", "/v1/fields", create, 409, "parcel_in_transfer")
	transfer("cancelled", uuid.New().String(), 3)
	field := post("alice", "/v1/fields", create, 201, "")
	plantings := "/v1/fields/" + field + "/plantings"

	// 種の確保を待っている間も、育っている間も使用中とする。止めないので、そのまま収穫できる
	planting := post("alice", plantings, `{"crop":"carrot"}`, 202, "")
	busy := uuid.New().String()
	transfer("requested", busy, 4)
	answers(busy, true, 1)
	send(event("inventory.seed_consumed", `{"plantingId":%q}`, planting))
	transfer("requested", busy, 4)
	answers(busy, true, 2)
	transfer("cancelled", busy, 5)
	now = epoch.Add(24 * time.Hour)
	post("alice", "/v1/plantings/"+planting+"/harvest", "", 200, "")

	sale := uuid.New().String()
	transfer("requested", sale, 6)
	answers(sale, false, 1)
	post("alice", plantings, `{"crop":"carrot"}`, 409, "parcel_in_transfer")
	transfer("requested", sale, 6) // 再送には、同じ答えを返す
	answers(sale, false, 2)

	// 買い手は空の畑を使え、売り手は使えない。遅れて届いた古い問い合わせと取り消しでは変わらない
	owner(`"bob"`, 7)
	transfer("requested", sale, 6)
	transfer("cancelled", sale, 6)
	answers(sale, false, 2)
	if fields("alice") != 0 || fields("bob") != 1 {
		t.Fatal("the field did not follow the owner")
	}
	post("alice", plantings, `{"crop":"carrot"}`, 403, "not_cultivator")
	send(event("inventory.seed_rejected", `{"plantingId":%q}`, post("bob", plantings, `{"crop":"carrot"}`, 202, "")))

	// 運営が買い取ると撤去し、Townに知らせる
	transfer("requested", uuid.New().String(), 8)
	owner("null", 9)
	if fields("bob") != 0 {
		t.Fatal("the field remains")
	}
	views := func(removed string) int {
		return count(t, pool, `SELECT max((envelope->'data'->>'version')::int) FROM outbox WHERE envelope->>'eventType' = 'farm.field_updated.v1'
			AND coalesce(envelope->'data'->>'removed', 'false') = $1 AND envelope->'data'->>'parcelId' = $2`, removed, parcel)
	}
	removed := views("true")
	if removed != views("false")+1 {
		t.Fatalf("removal version = %d, last version = %d", removed, views("false"))
	}
	post("bob", plantings, `{"crop":"carrot"}`, 403, "not_cultivator")

	// 次の所有者が作り直した畑の版は、撤去より新しい
	owner(`"carol"`, 10)
	post("carol", plantings, `{"crop":"carrot"}`, 404, "field_not_found")
	post("carol", "/v1/fields", create, 201, "")
	if views("false") != removed+1 || fields("carol") != 1 {
		t.Fatalf("version after the removal = %d, want %d", views("false"), removed+1)
	}

	// 種まきと停止が同時に届いても、どちらか一方だけが通る
	version := 10
	for i := range 20 {
		purchase := uuid.New().String()
		version++
		var wg sync.WaitGroup
		var code int
		var body map[string]any
		wg.Go(func() {
			code, body = call(t, handler, "carol", "POST", plantings, `{"crop":"carrot"}`, "Idempotency-Key", uuid.New().String())
		})
		wg.Go(func() {
			if err := service.HandleEvent(t.Context(), event("land.transfer_requested", `{"purchaseId":%q,"parcelId":%q,"version":%d}`, purchase, parcel, version)); err != nil {
				t.Error(err)
			}
		})
		wg.Wait()
		if code != 202 && code != 409 {
			t.Fatalf("round %d: %d %v", i, code, body)
		}
		answers(purchase, code == 202, 1)
		if code == 202 {
			send(event("inventory.seed_rejected", `{"plantingId":%q}`, body["id"]))
		}
		version++
		transfer("cancelled", purchase, version)
	}

	if err := service.HandleEvent(t.Context(), event("land.parcel_owner_changed", `{"parcelId":%q,"ownerId":"","version":99}`, parcel)); err == nil {
		t.Error("an empty owner was accepted")
	}
	if err := service.HandleEvent(t.Context(), event("land.transfer_requested", `{"purchaseId":%q,"parcelId":%q,"version":1}`, sale, uuid.New().String())); !errors.Is(err, domain.ErrParcelNotFound) {
		t.Errorf("unknown parcel: %v", err)
	}
}

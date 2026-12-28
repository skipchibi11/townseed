//go:build integration

package tests

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/townseed/townseed/services/farm/internal/application"
	"github.com/townseed/townseed/services/farm/internal/domain"
	"github.com/townseed/townseed/services/farm/internal/infrastructure/persistence"
	httpapi "github.com/townseed/townseed/services/farm/internal/presentation/http"
	"github.com/townseed/townseed/services/farm/migrations"
)

// 全員の地図に見せる様子は、畑を作った時、作物が育ち始めた時、収穫した時に知らせる。
func TestAnnounceFields(t *testing.T) {
	pool := openDatabase(t, "plantings, fields, parcels, outbox, processed_events")
	epoch := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)
	now := epoch
	service := application.NewService(persistence.NewStore(pool), func() time.Time { return now }, domain.Calendar{Epoch: epoch, Rate: 24})
	handler := httpapi.NewHandler(service, pool, authenticate, slog.New(slog.DiscardHandler))
	send := func(eventType, format string, args ...any) {
		t.Helper()
		for range 2 { // 別のイベントとして重複しても、知らせるのは1回だけ
			event := application.InboundEvent{ID: uuid.New().String(), Type: eventType, Data: fmt.Appendf(nil, format, args...)}
			if err := service.HandleEvent(t.Context(), event); err != nil {
				t.Fatal(err)
			}
		}
	}
	post := func(want int, path, body string) string {
		t.Helper()
		code, response := call(t, handler, "alice", "POST", path, body, "Idempotency-Key", uuid.New().String())
		if code != want {
			t.Fatalf("%s = %d %v, want %d", path, code, response, want)
		}
		return response["id"].(string)
	}
	parcel := uuid.New().String()
	send("land.parcel_owner_changed.v1", `{"parcelId":%q,"ownerId":"alice","use":"farmland","version":1}`, parcel)
	field := post(201, "/v1/fields", fmt.Sprintf(`{"parcelId":%q}`, parcel))
	post(200, "/v1/fields", fmt.Sprintf(`{"parcelId":%q}`, parcel))

	last := func() (event application.Event, data string) {
		t.Helper()
		var envelope []byte
		if err := pool.QueryRow(t.Context(), "SELECT envelope FROM outbox WHERE envelope->>'eventType' = 'farm.field_updated.v1' ORDER BY id DESC LIMIT 1").Scan(&envelope); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(envelope, &event); err != nil {
			t.Fatal(err)
		}
		encoded, _ := json.Marshal(event.Data)
		return event, string(encoded)
	}
	expect := func(version int, crop string) {
		t.Helper()
		if n := count(t, pool, "SELECT count(*) FROM outbox WHERE envelope->>'eventType' = 'farm.field_updated.v1'"); n != version {
			t.Fatalf("announcements = %d, want %d", n, version)
		}
		want := fmt.Sprintf(`{%s,"parcelId":%q,"startedAt":`, strings.Replace(crop, "|", fmt.Sprintf(`,"fieldId":%q,"maturesAt":`, field), 1), parcel)
		if _, got := last(); !strings.HasPrefix(got, want) || !strings.HasSuffix(got, fmt.Sprintf(`"version":%d}`, version)) {
			t.Fatalf("got %s, want prefix %s and version %d", got, want, version)
		}
	}
	expect(1, `"crop":null|null`)
	plantings := "/v1/fields/" + field + "/plantings"
	send("inventory.seed_rejected.v1", `{"plantingId":%q}`, post(202, plantings, `{"crop":"wheat"}`))
	planting := post(202, plantings, `{"crop":"wheat"}`)
	expect(1, `"crop":null|null`) // 種の確認中は、まだ何も植わっていない
	send("inventory.seed_consumed.v1", `{"plantingId":%q}`, planting)
	expect(2, `"crop":"wheat"|259200`)
	now = epoch.Add(3 * time.Hour)
	for range 2 {
		post(200, "/v1/plantings/"+planting+"/harvest", "")
	}
	expect(3, `"crop":null|null`)
	send("inventory.seed_consumed.v1", `{"plantingId":%q}`, post(202, plantings, `{"crop":"carrot"}`))
	expect(4, `"crop":"carrot"|345600`)

	// 後から加わったTownへの再通知は、通常の通知と同じ形になる
	before, sent := last()
	file, err := migrations.Files.ReadFile("00005_field_versions.sql")
	if err != nil {
		t.Fatal(err)
	}
	up, down, _ := strings.Cut(string(file), "-- +goose Down")
	if _, err := pool.Exec(t.Context(), "DELETE FROM outbox;"+down+up); err != nil {
		t.Fatal(err)
	}
	expectOne := count(t, pool, "SELECT count(*) FROM outbox")
	after, resent := last()
	if expectOne != 1 || after.ID == before.ID || after.ID == "" || after.CorrelationID == "" || after.AggregateID != field || time.Since(after.OccurredAt).Abs() > time.Minute {
		t.Fatalf("got %d announcements, %+v", expectOne, after)
	}
	if want := strings.Replace(sent, `"version":4`, `"version":1`, 1); resent != want {
		t.Fatalf("got %s, want %s", resent, want)
	}
}

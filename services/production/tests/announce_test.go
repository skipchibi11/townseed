//go:build integration

package tests

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/townseed/townseed/services/production/internal/application"
	"github.com/townseed/townseed/services/production/migrations"
)

// 全員の地図に見せる様子は、使えるようになった時と、見た目が変わった時だけ知らせる。
func TestAnnounceWorkshops(t *testing.T) {
	p := newProduction(t)
	id, parcel := p.mustInstall("alice")
	cancelled, _ := p.mustInstall("bob")
	p.deliver("wallet.hold_rejected", cancelled)
	p.expectRequests("production.workshop_updated", id, 0)
	p.expectRequests("production.workshop_updated", cancelled, 0)

	expect := func(version int, working bool) {
		t.Helper()
		want := fmt.Sprintf(`{"workshopId":%q,"parcelId":%q,"working":%t,"version":%d}`, id, parcel, working, version)
		p.expectRequests("production.workshop_updated", id, version)
		if n := count(t, p.pool, "SELECT count(*) FROM outbox WHERE envelope->>'eventType' = 'production.workshop_updated.v1' AND envelope->'data' = $1::jsonb", want); n != 1 {
			t.Fatalf("%s = %d, want 1", want, n)
		}
	}
	p.deliver("wallet.hold_placed", id)
	expect(1, false)
	p.deliver("wallet.hold_settled", id)
	p.deliver("inventory.issue_rejected", p.mustStart("alice", id, "flour", 1))
	expect(1, false)
	run := p.mustStart("alice", id, "flour", 1)
	p.deliver("inventory.issue_completed", run)
	expect(2, true)
	p.now = p.now.Add(time.Hour)
	p.finish(1)
	expect(2, true)
	p.deliver("inventory.receipt_completed", run)
	expect(3, false)
	p.deliver("inventory.issue_completed", p.mustStart("alice", id, "flour", 1))
	expect(4, true)

	// 後から加わったTownへの再通知は、通常の通知と同じ形で、使える加工場だけを知らせる
	last := func() (event application.Event) {
		t.Helper()
		var envelope []byte
		if err := p.pool.QueryRow(t.Context(), "SELECT envelope FROM outbox WHERE envelope->>'eventType' = 'production.workshop_updated.v1' ORDER BY id DESC LIMIT 1").Scan(&envelope); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(envelope, &event); err != nil {
			t.Fatal(err)
		}
		return event
	}
	before := last()
	file, err := migrations.Files.ReadFile("00004_workshop_versions.sql")
	if err != nil {
		t.Fatal(err)
	}
	up, down, _ := strings.Cut(string(file), "-- +goose Down")
	if _, err := p.pool.Exec(t.Context(), "DELETE FROM outbox;"+down+up); err != nil {
		t.Fatal(err)
	}
	if n := count(t, p.pool, "SELECT count(*) FROM outbox"); n != 1 {
		t.Fatalf("announcements = %d, want 1", n)
	}
	after := last()
	if after.ID == before.ID || after.ID == "" || after.CorrelationID == "" || after.AggregateID != id || time.Since(after.OccurredAt).Abs() > time.Minute {
		t.Fatalf("got %+v", after)
	}
	before.Data.(map[string]any)["version"] = 1
	sent, _ := json.Marshal(before.Data)
	resent, _ := json.Marshal(after.Data)
	if string(sent) != string(resent) {
		t.Fatalf("got %s, want %s", resent, sent)
	}
}

//go:build integration

package tests

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/townseed/townseed/services/land/internal/application"
	"github.com/townseed/townseed/services/land/migrations"
)

// 後から加わるサービスへの再通知は、通常の通知と同じ形で、所有者のいる区画だけを知らせる。
func TestAnnounceOwners(t *testing.T) {
	l := newLand(t)
	l.deliver(registered("alice"))
	var before application.Event
	read := func(event *application.Event) {
		t.Helper()
		var envelope []byte
		if err := l.pool.QueryRow(t.Context(), "DELETE FROM outbox RETURNING envelope").Scan(&envelope); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(envelope, event); err != nil {
			t.Fatal(err)
		}
	}
	read(&before)

	for _, name := range []string{"00006_announce_owners.sql", "00007_announce_owners_to_shop.sql", "00008_announce_owners_to_population.sql"} {
		migration, err := migrations.Files.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		up, _, _ := strings.Cut(string(migration), "-- +goose Down")
		if _, err := l.pool.Exec(t.Context(), up); err != nil {
			t.Fatal(err)
		}
		if n := count(t, l.pool, "SELECT count(*) FROM outbox"); n != 1 {
			t.Fatalf("announcements = %d, want 1", n)
		}
		var after application.Event
		read(&after)
		if after.ID == before.ID || after.ID == "" || after.CorrelationID == "" || time.Since(after.OccurredAt).Abs() > time.Minute {
			t.Fatalf("got %+v", after)
		}
		sent, _ := json.Marshal([]any{before.Type, before.AggregateID, before.Data})
		resent, _ := json.Marshal([]any{after.Type, after.AggregateID, after.Data})
		if string(sent) != string(resent) {
			t.Fatalf("got %s, want %s", resent, sent)
		}
	}
}

//go:build integration

package tests

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/townseed/townseed/services/player/internal/application"
	"github.com/townseed/townseed/services/player/internal/infrastructure/persistence"
	httpapi "github.com/townseed/townseed/services/player/internal/presentation/http"
)

func TestRegistration(t *testing.T) {
	pool := openDatabase(t, "players, outbox")
	reset := func(capacity int) {
		t.Helper()
		if _, err := pool.Exec(t.Context(), "UPDATE town_capacity SET registered = 0, max_players = $1", capacity); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), "UPDATE town_capacity SET registered = 0, max_players = 128")
	})
	reset(3)
	store := persistence.NewStore(pool)
	handler := httpapi.NewHandler(application.NewService(store, time.Now), pool, authenticate, slog.New(slog.DiscardHandler))

	if code, _ := call(t, handler, "alice", "GET", "/v1/players/me", ""); code != http.StatusNotFound {
		t.Fatalf("before registration: %d", code)
	}
	if code, _ := call(t, handler, "alice", "POST", "/v1/players", `{"displayName":""}`); code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid name: %d", code)
	}
	if code, _ := call(t, handler, "alice", "POST", "/v1/players", `{"displayName":"a","id":"bob"}`); code != http.StatusBadRequest {
		t.Fatalf("unknown field: %d", code)
	}

	// 同時に登録しても1人だけになる
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() { call(t, handler, "alice", "POST", "/v1/players", `{"displayName":"アリス"}`) })
	}
	wg.Wait()
	if n := count(t, pool, "SELECT registered FROM town_capacity"); n != 1 {
		t.Fatalf("registered = %d, want 1", n)
	}
	if n := count(t, pool, "SELECT count(*) FROM outbox"); n != 1 {
		t.Fatalf("events = %d, want 1", n)
	}

	// 定員を超えた同時登録は断る
	for i := range 6 {
		wg.Go(func() { call(t, handler, fmt.Sprintf("p%d", i), "POST", "/v1/players", `{"displayName":"x"}`) })
	}
	wg.Wait()
	if n := count(t, pool, "SELECT count(*) FROM players"); n != 3 {
		t.Fatalf("players = %d, want 3", n)
	}
	if code, body := call(t, handler, "late", "POST", "/v1/players", `{"displayName":"x"}`); code != http.StatusConflict {
		t.Fatalf("full town: %d %v", code, body)
	}
	if code, body := call(t, handler, "alice", "POST", "/v1/players", `{"displayName":"別名"}`); code != http.StatusOK || body["displayName"] != "アリス" {
		t.Fatalf("re-registration in a full town: %d %v", code, body)
	}
}

// 街が広がると定員が増える。重複や、順序の入れ替わった古い通知では変わらない。
func TestTownExpansionRaisesCapacity(t *testing.T) {
	pool := openDatabase(t, "players, outbox")
	restore := "UPDATE town_capacity SET registered = 0, max_players = 128"
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), restore) })
	if _, err := pool.Exec(t.Context(), restore+"; UPDATE town_capacity SET registered = 128"); err != nil {
		t.Fatal(err)
	}
	service := application.NewService(persistence.NewStore(pool), time.Now)
	handler := httpapi.NewHandler(service, pool, authenticate, slog.New(slog.DiscardHandler))
	if code, _ := call(t, handler, "early", "POST", "/v1/players", `{"displayName":"x"}`); code != http.StatusConflict {
		t.Fatalf("full town: %d", code)
	}
	expanded := func(starterParcels int) error {
		return service.HandleEvent(t.Context(), application.InboundEvent{ID: fmt.Sprint(starterParcels), Type: "land.town_expanded.v1",
			Data: fmt.Appendf(nil, `{"starterParcels":%d}`, starterParcels)})
	}
	for _, n := range []int{192, 256, 192, 256, 128} {
		if err := expanded(n); err != nil {
			t.Fatal(err)
		}
	}
	if n := count(t, pool, "SELECT max_players FROM town_capacity"); n != 256 {
		t.Fatalf("capacity = %d, want 256", n)
	}
	if err := expanded(0); err == nil {
		t.Fatal("an empty town was accepted")
	}
	if code, _ := call(t, handler, "early", "POST", "/v1/players", `{"displayName":"x"}`); code != http.StatusCreated {
		t.Fatalf("after the expansion: %d", code)
	}
}

func TestOutboxKeepsUnsentEvents(t *testing.T) {
	pool := openDatabase(t, "outbox")
	store := persistence.NewStore(pool)
	for _, id := range []string{"a", "b"} {
		if err := store.InTx(t.Context(), func(tx application.Tx) error {
			return tx.AppendEvent(t.Context(), application.Event{ID: id, AggregateID: id})
		}); err != nil {
			t.Fatal(err)
		}
	}
	failure := errors.New("unavailable")
	err := store.DrainOutbox(t.Context(), func(_ context.Context, messages []persistence.OutboxMessage) ([]int64, error) {
		return []int64{messages[0].ID}, failure
	})
	if !errors.Is(err, failure) {
		t.Fatalf("got %v", err)
	}
	var remaining []string
	if err := store.DrainOutbox(t.Context(), func(_ context.Context, messages []persistence.OutboxMessage) (sent []int64, _ error) {
		for _, m := range messages {
			remaining = append(remaining, m.AggregateID)
			sent = append(sent, m.ID)
		}
		return sent, nil
	}); err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(remaining) != "[b]" || count(t, pool, "SELECT count(*) FROM outbox") != 0 {
		t.Fatalf("remaining = %v", remaining)
	}
}

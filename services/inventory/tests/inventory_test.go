//go:build integration

package tests

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/townseed/townseed/services/inventory/internal/application"
	"github.com/townseed/townseed/services/inventory/internal/domain"
	"github.com/townseed/townseed/services/inventory/internal/infrastructure/persistence"
	httpapi "github.com/townseed/townseed/services/inventory/internal/presentation/http"
)

func newEvent(eventType, format string, args ...any) application.InboundEvent {
	return application.InboundEvent{ID: uuid.New().String(), Type: eventType, Data: fmt.Appendf(nil, format, args...)}
}

func planting(player string) application.InboundEvent {
	return newEvent("farm.planting_requested.v1", `{"plantingId":%q,"playerId":%q,"crop":"wheat"}`, uuid.New(), player)
}

func TestInventoryEvents(t *testing.T) {
	pool := openDatabase(t, "stocks, stock_movements, reservations, transfers, starter_grants, outbox, processed_events")
	service := application.NewService(persistence.NewStore(pool), time.Now)
	handler := httpapi.NewHandler(service, pool, authenticate, slog.New(slog.DiscardHandler))
	send := func(events ...application.InboundEvent) {
		t.Helper()
		for _, e := range events {
			if err := service.HandleEvent(t.Context(), e); err != nil {
				t.Fatal(err)
			}
		}
	}
	stock := func(item string) int {
		t.Helper()
		return count(t, pool, "SELECT coalesce(sum(on_hand), 0) FROM stocks WHERE player_id = 'alice' AND item_id = $1", item)
	}
	results := func(eventType string) int {
		t.Helper()
		return count(t, pool, "SELECT count(*) FROM outbox WHERE envelope->>'eventType' = $1", eventType)
	}

	// 種の初期付与は、重複配信でも再通知でも1回だけ
	registered := func() application.InboundEvent {
		return newEvent("player.registered.v1", `{"playerId":"alice"}`)
	}
	first := registered()
	send(first, first, registered())
	if stock("wheat_seed") != 3 || stock("tomato_seed") != 3 {
		t.Fatalf("starter seeds = %d, %d", stock("wheat_seed"), stock("tomato_seed"))
	}

	// 種3個に対して10件を同時に要求し、それぞれ2回配信する
	var wg sync.WaitGroup
	for range 10 {
		event := planting("alice")
		for range 2 {
			wg.Go(func() {
				if err := service.HandleEvent(t.Context(), event); err != nil {
					t.Error(err)
				}
			})
		}
	}
	wg.Wait()
	if stock("wheat_seed") != 0 || results("inventory.seed_consumed.v1") != 3 || results("inventory.seed_rejected.v1") != 7 {
		t.Fatalf("seeds %d, consumed %d, rejected %d", stock("wheat_seed"), results("inventory.seed_consumed.v1"), results("inventory.seed_rejected.v1"))
	}

	harvest := newEvent("farm.crop_harvested.v1", `{"plantingId":%q,"playerId":"alice","crop":"wheat","produce":8,"seeds":1}`, uuid.New())
	send(harvest, harvest)
	if stock("wheat") != 8 || stock("wheat_seed") != 1 {
		t.Fatalf("after harvest: wheat %d, seeds %d", stock("wheat"), stock("wheat_seed"))
	}

	// 失敗したイベントは処理済みにならず、在庫も変えない
	broken := newEvent("farm.crop_harvested.v1", `{"plantingId":%q,"playerId":"alice","crop":"wheat","produce":5,"seeds":0}`, uuid.New())
	if err := service.HandleEvent(t.Context(), broken); !errors.Is(err, domain.ErrInvalidQuantity) {
		t.Fatalf("got %v", err)
	}
	if stock("wheat") != 8 || count(t, pool, "SELECT count(*) FROM processed_events WHERE event_id = $1", broken.ID) != 0 {
		t.Fatal("failed event left partial changes")
	}

	if n := count(t, pool, `SELECT count(*) FROM stocks s WHERE on_hand <>
		(SELECT coalesce(sum(quantity), 0) FROM stock_movements m WHERE m.player_id = s.player_id AND m.item_id = s.item_id)`); n != 0 {
		t.Fatalf("%d stocks differ from their movements", n)
	}

	code, body := call(t, handler, "bob", "GET", "/v1/stocks", "")
	if stocks, ok := body["stocks"].([]any); code != http.StatusOK || !ok || len(stocks) != 0 {
		t.Fatalf("bob sees %d %v", code, body)
	}
}

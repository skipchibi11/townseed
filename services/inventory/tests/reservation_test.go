//go:build integration

package tests

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/townseed/townseed/services/inventory/internal/application"
	"github.com/townseed/townseed/services/inventory/internal/domain"
	"github.com/townseed/townseed/services/inventory/internal/infrastructure/persistence"
	httpapi "github.com/townseed/townseed/services/inventory/internal/presentation/http"
)

type inventory struct {
	*testing.T
	pool    *pgxpool.Pool
	service *application.Service
	handler http.Handler
}

// newInventory は、それぞれのプレイヤーに小麦を100個持たせる。
func newInventory(t *testing.T, players ...string) inventory {
	pool := openDatabase(t, "stocks, stock_movements, reservations, transfers, starter_grants, outbox, processed_events")
	service := application.NewService(persistence.NewStore(pool), time.Now)
	i := inventory{t, pool, service, httpapi.NewHandler(service, pool, authenticate, slog.New(slog.DiscardHandler))}
	for _, player := range players {
		i.send(newEvent("farm.crop_harvested.v1", `{"plantingId":%q,"playerId":%q,"crop":"wheat","produce":100,"seeds":1}`, uuid.New(), player))
	}
	t.Cleanup(i.checkStocks)
	return i
}

// checkStocks は、どの操作の後でも成り立つべき在庫、履歴、引当の関係を確認する。
func (i inventory) checkStocks() {
	for what, query := range map[string]string{
		"履歴と一致しない在庫": `SELECT count(*) FROM stocks s WHERE on_hand <>
			(SELECT coalesce(sum(quantity), 0) FROM stock_movements m WHERE m.player_id = s.player_id AND m.item_id = s.item_id)`,
		"引当と一致しない在庫": `SELECT count(*) FROM stocks s WHERE reserved <>
			(SELECT coalesce(sum(remaining), 0) FROM reservations r WHERE r.player_id = s.player_id AND r.item_id = s.item_id)`,
	} {
		var n int
		// 後始末の時点ではテストのcontextが終わっているため、別のcontextを使う
		if err := i.pool.QueryRow(context.Background(), query).Scan(&n); err != nil || n != 0 {
			i.Errorf("%s: %d, %v", what, n, err)
		}
	}
}

func (i inventory) send(events ...application.InboundEvent) {
	i.Helper()
	for _, e := range events {
		if err := i.service.HandleEvent(i.Context(), e); err != nil {
			i.Fatalf("%s: %v", e.Type, err)
		}
	}
}

// sendAll は、すべてのイベントを同時に2回ずつ配信する。
func (i inventory) sendAll(events ...application.InboundEvent) {
	i.Helper()
	var wg sync.WaitGroup
	for _, e := range events {
		for range 2 {
			wg.Go(func() {
				if err := i.service.HandleEvent(i.Context(), e); err != nil {
					i.Errorf("%s: %v", e.Type, err)
				}
			})
		}
	}
	wg.Wait()
}

func (i inventory) expectWheat(player string, onHand, reserved float64) {
	i.Helper()
	_, body := call(i.T, i.handler, player, "GET", "/v1/stocks", "")
	for _, item := range body["stocks"].([]any) {
		if s := item.(map[string]any); s["item"] == "wheat" {
			if s["onHand"] != onHand || s["reserved"] != reserved || s["available"] != onHand-reserved {
				i.Fatalf("%s has %v, want %v with %v reserved", player, s, onHand, reserved)
			}
			return
		}
	}
	if onHand != 0 {
		i.Fatalf("%s has no wheat, want %v", player, onHand)
	}
}

func (i inventory) expectEvents(eventType, reservation string, want int) {
	i.Helper()
	if n := count(i.T, i.pool, "SELECT count(*) FROM outbox WHERE envelope->>'eventType' = $1 AND aggregate_id = $2", eventType, reservation); n != want {
		i.Fatalf("%s = %d, want %d", eventType, n, want)
	}
}

func reserve(id, owner, item string, quantity int) application.InboundEvent {
	return newEvent("inventory.reservation_requested.v1", `{"reservationId":%q,"ownerId":%q,"item":%q,"quantity":%d}`, id, owner, item, quantity)
}

func transfer(id, reservation, recipient string, quantity int) application.InboundEvent {
	return newEvent("inventory.transfer_requested.v1", `{"transferId":%q,"reservationId":%q,"recipientId":%q,"quantity":%d}`, id, reservation, recipient, quantity)
}

func release(reservation string) application.InboundEvent {
	return newEvent("inventory.release_requested.v1", `{"reservationId":%q}`, reservation)
}

func newID() string { return uuid.New().String() }

func TestReservationLifecycle(t *testing.T) {
	i := newInventory(t, "alice")
	id, first := newID(), newID()
	i.sendAll(reserve(id, "alice", "wheat", 60))
	i.expectWheat("alice", 100, 60)

	i.sendAll(transfer(first, id, "bob", 20))
	i.send(transfer(newID(), id, "carol", 10))
	i.expectWheat("alice", 70, 30)
	i.expectWheat("bob", 20, 0)
	i.expectWheat("carol", 10, 0)

	// 別のイベントとして再送された依頼には同じ結果を返し、在庫は動かさない
	i.send(reserve(id, "alice", "wheat", 60), transfer(first, id, "bob", 20))
	i.expectWheat("alice", 70, 30)
	i.expectWheat("bob", 20, 0)
	i.expectEvents("inventory.reservation_placed.v1", id, 2)
	i.expectEvents("inventory.transfer_completed.v1", id, 3)

	i.sendAll(release(id))
	i.send(release(id))
	i.expectWheat("alice", 70, 0)
	i.expectEvents("inventory.reservation_released.v1", id, 2)

	// 解除後の移転は断る
	i.send(transfer(newID(), id, "bob", 1))
	i.expectEvents("inventory.transfer_rejected.v1", id, 1)
	i.expectWheat("bob", 20, 0)
}

func TestRejectedReservation(t *testing.T) {
	i := newInventory(t, "alice")
	for _, tt := range []struct {
		item, reason string
	}{{"wheat", "insufficient_stock"}, {"carrot", "insufficient_stock"}, {"gold", "unknown_item"}} {
		id := newID()
		request := reserve(id, "alice", tt.item, 101)
		i.sendAll(request)
		if n := count(t, i.pool, "SELECT count(*) FROM outbox WHERE aggregate_id = $1 AND envelope->'data'->>'reason' = $2", id, tt.reason); n != 1 {
			t.Fatalf("%s: %d events with %s", tt.item, n, tt.reason)
		}
	}
	i.expectWheat("alice", 100, 0)
}

// 引当済みの種は植えられない。
func TestReservedSeedCannotBePlanted(t *testing.T) {
	i := newInventory(t, "alice")
	i.send(reserve(newID(), "alice", "wheat_seed", 1), planting("alice"))
	if n := count(t, i.pool, "SELECT count(*) FROM outbox WHERE envelope->>'eventType' = 'inventory.seed_rejected.v1'"); n != 1 {
		t.Fatalf("rejected = %d, want 1", n)
	}
}

// 処理できない依頼は、処理済みにならず、在庫も変えない。
func TestInvalidRequests(t *testing.T) {
	i := newInventory(t, "alice")
	id, done, rejected := newID(), newID(), newID()
	i.send(reserve(id, "alice", "wheat", 50), transfer(done, id, "bob", 10), reserve(rejected, "alice", "wheat", 999))
	for name, tt := range map[string]struct {
		event application.InboundEvent
		want  error
	}{
		"負の引当":       {reserve(newID(), "alice", "wheat", -1), domain.ErrInvalidReservation},
		"条件の違う引当の再送": {reserve(id, "alice", "wheat", 51), nil},
		"条件の違う移転の再送": {transfer(done, id, "carol", 10), nil},
		"負の移転":       {transfer(newID(), id, "bob", -1), domain.ErrInvalidTransfer},
		"自分への移転":     {transfer(newID(), id, "alice", 1), domain.ErrInvalidTransfer},
		"存在しない引当の移転": {transfer(newID(), newID(), "bob", 1), nil},
		"存在しない引当の解除": {release(newID()), nil},
		"断った引当の解除":   {release(rejected), domain.ErrInvalidTransition},
	} {
		err := i.service.HandleEvent(t.Context(), tt.event)
		if err == nil || (tt.want != nil && !errors.Is(err, tt.want)) {
			t.Errorf("%s: got %v", name, err)
		}
		if count(t, i.pool, "SELECT count(*) FROM processed_events WHERE event_id = $1", tt.event.ID) != 0 {
			t.Errorf("%s: marked as processed", name)
		}
	}
	i.expectWheat("alice", 90, 40)
	i.expectWheat("bob", 10, 0)
}

// 在庫を超える引当と、残りを超える移転を同時に求めても、ある分だけを使う。
func TestConcurrentRequests(t *testing.T) {
	i := newInventory(t, "alice")
	var requests []application.InboundEvent
	for range 10 {
		requests = append(requests, reserve(newID(), "alice", "wheat", 30))
	}
	i.sendAll(requests...)
	i.expectWheat("alice", 100, 90)

	var id string
	if err := i.pool.QueryRow(t.Context(), "SELECT id::text FROM reservations WHERE status = 'placed' LIMIT 1").Scan(&id); err != nil {
		t.Fatal(err)
	}
	requests = nil
	for range 10 {
		requests = append(requests, transfer(newID(), id, "bob", 7))
	}
	i.sendAll(requests...)
	i.expectWheat("alice", 72, 62)
	i.expectWheat("bob", 28, 0)
	i.expectEvents("inventory.transfer_completed.v1", id, 4)
	i.expectEvents("inventory.transfer_rejected.v1", id, 6)
}

// 互いに移転し、同時に収穫と解除が起きても、待ち合って止まらない。
func TestConcurrentTransfersBothWays(t *testing.T) {
	i := newInventory(t, "alice", "bob")
	there, back := newID(), newID()
	i.send(reserve(there, "alice", "wheat", 50), reserve(back, "bob", "wheat", 50))
	var events []application.InboundEvent
	for range 10 {
		unused := newID()
		i.send(reserve(unused, "bob", "wheat", 1))
		events = append(events, transfer(newID(), there, "bob", 5), transfer(newID(), back, "alice", 3), release(unused),
			newEvent("farm.crop_harvested.v1", `{"plantingId":%q,"playerId":"alice","crop":"wheat","produce":1,"seeds":1}`, uuid.New()))
	}
	i.sendAll(events...)
	i.expectWheat("alice", 90, 0)
	i.expectWheat("bob", 120, 20)
}

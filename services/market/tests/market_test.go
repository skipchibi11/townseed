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
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/townseed/townseed/services/market/internal/application"
	"github.com/townseed/townseed/services/market/internal/domain"
	"github.com/townseed/townseed/services/market/internal/infrastructure/persistence"
	httpapi "github.com/townseed/townseed/services/market/internal/presentation/http"
)

type market struct {
	*testing.T
	pool    *pgxpool.Pool
	service *application.Service
	handler http.Handler
	now     time.Time
}

func newMarket(t *testing.T) *market {
	pool := openDatabase(t, "listings, orders, outbox, processed_events")
	m := &market{T: t, pool: pool, now: time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)}
	m.service = application.NewService(persistence.NewStore(pool), func() time.Time { return m.now }, 24)
	m.handler = httpapi.NewHandler(m.service, pool, authenticate, slog.New(slog.DiscardHandler))
	t.Cleanup(m.checkRemaining)
	return m
}

// checkRemaining は、出品した数が、残りと取り消していない注文の合計に一致することを確認する。
func (m *market) checkRemaining() {
	var n int
	// 後始末の時点ではテストのcontextが終わっているため、別のcontextを使う
	if err := m.pool.QueryRow(context.Background(), `SELECT count(*) FROM listings l WHERE quantity - remaining <>
		(SELECT coalesce(sum(quantity), 0) FROM orders o WHERE o.listing_id = l.id AND o.status <> 'cancelled')`).Scan(&n); err != nil || n != 0 {
		m.Errorf("%d listings differ from their orders, %v", n, err)
	}
}

func newKey() string { return uuid.New().String() }

func (m *market) post(player, path, body, key string) (int, map[string]any) {
	m.Helper()
	return call(m.T, m.handler, player, "POST", path, body, "Idempotency-Key", key)
}

func (m *market) order(buyer, listing string, quantity int, key string) (int, map[string]any) {
	m.Helper()
	return m.post(buyer, "/v1/listings/"+listing+"/orders", fmt.Sprintf(`{"quantity":%d}`, quantity), key)
}

func (m *market) mustOrder(buyer, listing string, quantity int) string {
	m.Helper()
	code, body := m.order(buyer, listing, quantity, newKey())
	if code != 202 || body["status"] != "pending" {
		m.Fatalf("order = %d %v", code, body)
	}
	return body["id"].(string)
}

// list は小麦を出品する。
func (m *market) list(seller string, price, quantity int) string {
	m.Helper()
	code, body := m.post(seller, "/v1/listings", fmt.Sprintf(`{"item":"wheat","unitPrice":%d,"quantity":%d}`, price, quantity), newKey())
	if code != 202 || body["status"] != "reserving" || body["mine"] != true {
		m.Fatalf("listing = %d %v", code, body)
	}
	return body["id"].(string)
}

func (m *market) open(seller string, price, quantity int) string {
	m.Helper()
	id := m.list(seller, price, quantity)
	m.deliver("inventory.reservation_placed", id, id)
	return id
}

// result は、出品と注文のIDから、WalletかInventoryの結果を作る。
func result(name, listing, order string) application.InboundEvent {
	data := fmt.Appendf(nil, `{"holdId":%q,"transferId":%q,"reservationId":%q,"reason":"insufficient_funds"}`, order, order, listing)
	return application.InboundEvent{ID: uuid.New().String(), Type: name + ".v1", Data: data}
}

// deliver は、同じ結果を、同じイベントとして同時に2回、別のイベントとしてもう1回届ける。
func (m *market) deliver(name, listing, order string) {
	m.Helper()
	event := result(name, listing, order)
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() {
			if err := m.service.HandleEvent(m.Context(), event); err != nil {
				m.Errorf("%s: %v", name, err)
			}
		})
	}
	wg.Wait()
	if err := m.service.HandleEvent(m.Context(), result(name, listing, order)); err != nil {
		m.Fatalf("%s again: %v", name, err)
	}
}

func (m *market) complete(listing, order string) {
	m.Helper()
	m.deliver("wallet.hold_placed", listing, order)
	m.deliver("inventory.transfer_completed", listing, order)
	m.deliver("wallet.hold_settled", listing, order)
	m.expectOrder(order, "completed", "")
}

func (m *market) expectOrder(id, status, reason string) {
	m.Helper()
	var gotStatus, gotReason string
	if err := m.pool.QueryRow(m.Context(), "SELECT status, cancel_reason FROM orders WHERE id = $1", id).Scan(&gotStatus, &gotReason); err != nil || gotStatus != status || gotReason != reason {
		m.Fatalf("order is %s %q, %v; want %s %q", gotStatus, gotReason, err, status, reason)
	}
}

func (m *market) expectListing(id, status string, remaining int) {
	m.Helper()
	var got string
	var n int
	if err := m.pool.QueryRow(m.Context(), "SELECT status, remaining FROM listings WHERE id = $1", id).Scan(&got, &n); err != nil || got != status || n != remaining {
		m.Fatalf("listing is %s with %d, %v; want %s with %d", got, n, err, status, remaining)
	}
}

func (m *market) expectRequests(eventType, aggregate string, want int) {
	m.Helper()
	if n := count(m.T, m.pool, "SELECT count(*) FROM outbox WHERE envelope->>'eventType' = $1 AND aggregate_id = $2", eventType+".v1", aggregate); n != want {
		m.Fatalf("%s = %d, want %d", eventType, n, want)
	}
}

func (m *market) openListings(player, query string) []any {
	m.Helper()
	code, body := call(m.T, m.handler, player, "GET", "/v1/listings"+query, "")
	if code != 200 {
		m.Fatalf("listings = %d %v", code, body)
	}
	return body["listings"].([]any)
}

func TestTrade(t *testing.T) {
	m := newMarket(t)
	listing := m.list("alice", 30, 5)
	if n := len(m.openListings("bob", "")); n != 0 {
		t.Fatalf("%d listings are open before the reservation", n)
	}
	m.deliver("inventory.reservation_placed", listing, listing)
	if open := m.openListings("bob", "?item=wheat"); len(open) != 1 || open[0].(map[string]any)["mine"] != false {
		t.Fatalf("open listings = %v", open)
	}
	if n := len(m.openListings("bob", "?item=carrot")); n != 0 {
		t.Fatalf("carrot listings = %d", n)
	}

	first := m.mustOrder("bob", listing, 2)
	m.expectListing(listing, "open", 3)
	if code, _ := call(t, m.handler, "carol", "GET", "/v1/orders/"+first, ""); code != 404 {
		t.Fatalf("carol sees bob's order: %d", code)
	}
	m.complete(listing, first)
	m.expectRequests("wallet.hold_requested", first, 1)
	m.expectRequests("inventory.transfer_requested", listing, 1)
	m.expectRequests("wallet.settlement_requested", first, 1)

	// 残りをすべて注文しても、完了するまでは完売にならない
	last := m.mustOrder("carol", listing, 3)
	m.expectListing(listing, "open", 0)
	m.complete(listing, last)
	m.expectListing(listing, "sold_out", 0)
	m.expectRequests("inventory.release_requested", listing, 0)

	if _, body := call(t, m.handler, "bob", "GET", "/v1/orders", ""); len(body["orders"].([]any)) != 1 {
		t.Fatalf("bob's orders = %v", body)
	}
	if _, body := call(t, m.handler, "alice", "GET", "/v1/listings/mine", ""); len(body["listings"].([]any)) != 1 {
		t.Fatalf("alice's listings = %v", body)
	}
}

func TestCompensation(t *testing.T) {
	m := newMarket(t)
	listing := m.open("alice", 30, 5)

	poor := m.mustOrder("bob", listing, 2)
	m.deliver("wallet.hold_rejected", listing, poor)
	m.expectOrder(poor, "cancelled", "insufficient_funds")
	m.expectListing(listing, "open", 5)

	// 商品を移転できなければ、代金の確保を解除してから取り消す
	failed := m.mustOrder("bob", listing, 5)
	m.deliver("wallet.hold_placed", listing, failed)
	m.deliver("inventory.transfer_rejected", listing, failed)
	m.expectOrder(failed, "compensating", "")
	m.expectListing(listing, "open", 0)
	m.expectRequests("wallet.release_requested", failed, 1)
	m.deliver("wallet.hold_released", listing, failed)
	m.expectOrder(failed, "cancelled", "goods_unavailable")
	m.expectListing(listing, "open", 5)

	rejected := m.list("alice", 30, 5)
	m.deliver("inventory.reservation_rejected", rejected, rejected)
	m.expectListing(rejected, "rejected", 5)
}

// 取り下げは、進行中の注文を取り消さず、すべて終わってから引当を解除する。
func TestWithdrawal(t *testing.T) {
	m := newMarket(t)
	listing := m.open("alice", 30, 5)
	paid, cancelled := m.mustOrder("bob", listing, 1), m.mustOrder("carol", listing, 2)
	path := "/v1/listings/" + listing + "/withdrawal"
	if code, _ := m.post("bob", path, "", ""); code != 403 {
		t.Fatalf("bob withdrew alice's listing: %d", code)
	}
	for range 2 {
		if code, body := m.post("alice", path, "", ""); code != 202 || body["status"] != "withdrawing" {
			t.Fatalf("withdrawal = %d %v", code, body)
		}
	}
	if code, _ := m.order("dave", listing, 1, newKey()); code != 409 {
		t.Fatalf("ordered a withdrawn listing: %d", code)
	}
	m.complete(listing, paid)
	m.expectRequests("inventory.release_requested", listing, 0)
	m.deliver("wallet.hold_rejected", listing, cancelled)
	m.expectRequests("inventory.release_requested", listing, 1)
	m.deliver("inventory.reservation_released", listing, listing)
	m.expectListing(listing, "withdrawn", 4)

	idle := m.open("alice", 30, 5)
	m.post("alice", "/v1/listings/"+idle+"/withdrawal", "", "")
	m.expectRequests("inventory.release_requested", idle, 1)
}

func TestRequests(t *testing.T) {
	m := newMarket(t)
	key := newKey()
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			if code, body := m.post("alice", "/v1/listings", `{"item":"wheat","unitPrice":30,"quantity":5}`, key); code != 202 {
				t.Errorf("listing = %d %v", code, body)
			}
		})
	}
	wg.Wait()
	if n := count(t, m.pool, "SELECT count(*) FROM listings"); n != 1 {
		t.Fatalf("listings = %d, want 1", n)
	}
	listing := m.open("alice", 30, 5)
	orderKey := newKey()
	for range 10 {
		wg.Go(func() {
			if code, body := m.order("bob", listing, 2, orderKey); code != 202 {
				t.Errorf("order = %d %v", code, body)
			}
		})
	}
	wg.Wait()
	m.expectListing(listing, "open", 3)

	reserving := m.list("alice", 30, 5)
	for _, tt := range []struct {
		name, player, path, body, key string
		status                        int
		code                          string
	}{
		{"出品のキーの使い回し", "alice", "/v1/listings", `{"item":"wheat","unitPrice":31,"quantity":5}`, key, 422, "idempotency_key_reused"},
		{"価格が0", "alice", "/v1/listings", `{"item":"wheat","unitPrice":0,"quantity":5}`, newKey(), 422, "invalid_listing"},
		{"小数の価格", "alice", "/v1/listings", `{"item":"wheat","unitPrice":1.5,"quantity":5}`, newKey(), 400, "invalid_request"},
		{"出品のキーがない", "alice", "/v1/listings", `{"item":"wheat","unitPrice":1,"quantity":5}`, "", 400, "idempotency_key_required"},
		{"注文のキーの使い回し", "bob", "/v1/listings/" + listing + "/orders", `{"quantity":1}`, orderKey, 422, "idempotency_key_reused"},
		{"残りを超える注文", "bob", "/v1/listings/" + listing + "/orders", `{"quantity":4}`, newKey(), 409, "insufficient_remaining"},
		{"負の注文", "bob", "/v1/listings/" + listing + "/orders", `{"quantity":-1}`, newKey(), 422, "invalid_quantity"},
		{"自分の出品への注文", "alice", "/v1/listings/" + listing + "/orders", `{"quantity":1}`, newKey(), 409, "own_listing"},
		{"引当待ちへの注文", "bob", "/v1/listings/" + reserving + "/orders", `{"quantity":1}`, newKey(), 409, "listing_not_open"},
		{"存在しない出品", "bob", "/v1/listings/" + newKey() + "/orders", `{"quantity":1}`, newKey(), 404, "listing_not_found"},
	} {
		code, body := m.post(tt.player, tt.path, tt.body, tt.key)
		if failure, _ := body["error"].(map[string]any); code != tt.status || failure["code"] != tt.code {
			t.Errorf("%s: %d %v, want %d %s", tt.name, code, body, tt.status, tt.code)
		}
	}
}

// 同時に注文しても、出品した数を超えて売れない。
func TestConcurrentOrders(t *testing.T) {
	m := newMarket(t)
	listing := m.open("alice", 30, 10)
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			if code, body := m.order(fmt.Sprintf("p%d", i), listing, 3, newKey()); code != 202 && code != 409 {
				t.Errorf("order = %d %v", code, body)
			}
		})
	}
	wg.Wait()
	if n := count(t, m.pool, "SELECT count(*) FROM orders"); n != 3 {
		t.Fatalf("orders = %d, want 3", n)
	}
	m.expectListing(listing, "open", 1)

	// 取り下げと、すべての注文の結果が同時に届いても、引当の解除は1回だけ依頼する
	rows, err := m.pool.Query(t.Context(), "SELECT id::text FROM orders")
	if err != nil {
		t.Fatal(err)
	}
	var orders []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		orders = append(orders, id)
	}
	wg.Go(func() { m.post("alice", "/v1/listings/"+listing+"/withdrawal", "", "") })
	for _, id := range orders {
		wg.Go(func() {
			if err := m.service.HandleEvent(t.Context(), result("wallet.hold_rejected", listing, id)); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	m.expectListing(listing, "withdrawing", 10)
	m.expectRequests("inventory.release_requested", listing, 1)
}

// 知らないIDの結果は無視し、矛盾する結果はエラーにする。
func TestUnexpectedResults(t *testing.T) {
	m := newMarket(t)
	for _, name := range []string{
		"wallet.hold_placed", "wallet.hold_rejected", "wallet.hold_settled", "wallet.hold_released",
		"inventory.reservation_placed", "inventory.reservation_rejected", "inventory.reservation_released",
		"inventory.transfer_completed", "inventory.transfer_rejected",
	} {
		m.deliver(name, newKey(), newKey())
	}
	listing := m.open("alice", 30, 5)
	order := m.mustOrder("bob", listing, 5)
	early := result("wallet.hold_settled", listing, order)
	if err := m.service.HandleEvent(t.Context(), early); !errors.Is(err, domain.ErrInvalidTransition) {
		t.Fatalf("got %v", err)
	}
	if count(t, m.pool, "SELECT count(*) FROM processed_events WHERE event_id = $1", early.ID) != 0 {
		t.Fatal("contradictory result was marked as processed")
	}
	m.expectOrder(order, "pending", "")
}

func TestResendStalled(t *testing.T) {
	m := newMarket(t)
	resend := func(want int) {
		t.Helper()
		if n, err := m.service.ResendStalled(t.Context()); err != nil || n != want {
			t.Fatalf("resent %d, %v; want %d", n, err, want)
		}
	}
	// stall は、結果が届かないまま時間が過ぎたときに、1回だけ再送することを確認する。
	stall := func(eventType, aggregate string) {
		t.Helper()
		resend(0)
		m.now = m.now.Add(application.StalledAfter)
		resend(1)
		resend(0)
		m.expectRequests(eventType, aggregate, 2)
	}
	listing := m.list("alice", 30, 5)
	stall("inventory.reservation_requested", listing)
	m.deliver("inventory.reservation_placed", listing, listing)

	order := m.mustOrder("bob", listing, 1)
	stall("wallet.hold_requested", order)
	m.post("alice", "/v1/listings/"+listing+"/withdrawal", "", "")
	m.deliver("wallet.hold_placed", listing, order)
	stall("inventory.transfer_requested", listing) // 取り下げ中の出品は、注文が終わるまで再送しない
	m.deliver("inventory.transfer_completed", listing, order)
	stall("wallet.settlement_requested", order)
	m.deliver("wallet.hold_settled", listing, order)
	stall("inventory.release_requested", listing)
	m.deliver("inventory.reservation_released", listing, listing)
	m.now = m.now.Add(time.Hour)
	resend(0)
}

func TestMarketPrices(t *testing.T) {
	m := newMarket(t)
	prices := func() []any {
		t.Helper()
		_, body := call(t, m.handler, "bob", "GET", "/v1/market-prices", "")
		return body["marketPrices"].([]any)
	}
	trade := func(price, quantity int) {
		t.Helper()
		listing := m.open("alice", price, quantity)
		m.complete(listing, m.mustOrder("bob", listing, quantity))
	}
	expect := func(last, average, volume any) {
		t.Helper()
		got := prices()[0].(map[string]any)
		if got["item"] != "wheat" || got["lastPrice"] != last || got["averagePrice"] != average || got["volume"] != volume {
			t.Fatalf("price = %v, want %v, %v, %v", got, last, average, volume)
		}
	}
	// 進行中の注文は、成立した取引に含めない
	m.mustOrder("bob", m.open("alice", 999, 1), 1)
	if n := len(prices()); n != 0 {
		t.Fatalf("%d prices without trades", n)
	}
	trade(10, 1)
	m.now = m.now.Add(time.Hour)
	trade(21, 3)
	expect(21.0, 18.0, 4.0) // (10 + 63) / 4 = 18.25

	// ゲーム内7日間は、24倍速で現実の7時間
	m.now = m.now.Add(6*time.Hour + time.Minute)
	expect(21.0, 21.0, 3.0)
	m.now = m.now.Add(time.Hour)
	expect(21.0, nil, 0.0)
}

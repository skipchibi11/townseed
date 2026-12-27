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

	"github.com/townseed/townseed/services/shop/internal/application"
	"github.com/townseed/townseed/services/shop/internal/domain"
	"github.com/townseed/townseed/services/shop/internal/infrastructure/persistence"
	httpapi "github.com/townseed/townseed/services/shop/internal/presentation/http"
)

type shops struct {
	*testing.T
	pool    *pgxpool.Pool
	service *application.Service
	handler http.Handler
	now     time.Time
}

// newShops の時計では、現実の1時間がゲーム内の1日になる。
func newShops(t *testing.T) *shops {
	epoch := time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)
	s := &shops{T: t, pool: openDatabase(t, "sales, displays, shops, parcels, outbox, processed_events"), now: epoch}
	s.service = application.NewService(persistence.NewStore(s.pool), func() time.Time { return s.now }, domain.Calendar{Epoch: epoch, Rate: 24})
	s.handler = httpapi.NewHandler(s.service, s.pool, authenticate, slog.New(slog.DiscardHandler))
	t.Cleanup(s.checkSales)
	return s
}

// checkSales は、どの操作の後でも、並べた数が残りと売れた数の合計に一致することを確認する。
func (s *shops) checkSales() {
	var n int
	// 後始末の時点ではテストのcontextが終わっているため、別のcontextを使う
	err := s.pool.QueryRow(context.Background(), `SELECT count(*) FROM displays d WHERE quantity - remaining <>
		(SELECT coalesce(sum(quantity), 0) FROM sales WHERE display_id = d.id AND total = quantity * d.unit_price)`).Scan(&n)
	if err != nil || n != 0 {
		s.Errorf("販売と一致しない陳列: %d, %v", n, err)
	}
}

func newID() string { return uuid.New().String() }

func newEvent(eventType, format string, args ...any) application.InboundEvent {
	return application.InboundEvent{ID: newID(), Type: eventType + ".v1", Data: fmt.Appendf(nil, format, args...)}
}

// result は、店舗か陳列か支払いのIDから、WalletかInventoryの結果を作る。
func result(name, id string) application.InboundEvent {
	reason := "insufficient_stock"
	if name == "wallet.hold_rejected" {
		reason = "insufficient_funds"
	}
	return newEvent(name, `{"holdId":%q,"reservationId":%q,"payoutId":%q,"reason":%q}`, id, id, id, reason)
}

func issued(sale, display string) application.InboundEvent {
	return newEvent("inventory.reserved_issue_completed", `{"issueId":%q,"reservationId":%q}`, sale, display)
}

func (s *shops) handle(event application.InboundEvent) error {
	return s.service.HandleEvent(s.Context(), event)
}

// deliver は、同じ結果を、同じイベントとして同時に2回、別のイベントとしてもう1回届ける。
func (s *shops) deliver(event application.InboundEvent) {
	s.Helper()
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() {
			if err := s.handle(event); err != nil {
				s.Errorf("%s: %v", event.Type, err)
			}
		})
	}
	wg.Wait()
	event.ID = newID()
	if err := s.handle(event); err != nil {
		s.Fatalf("%s again: %v", event.Type, err)
	}
}

func (s *shops) parcel(owner, use string) string {
	s.Helper()
	id := newID()
	if err := s.handle(newEvent("land.parcel_owner_changed", `{"parcelId":%q,"ownerId":%q,"use":%q,"version":1}`, id, owner, use)); err != nil {
		s.Fatal(err)
	}
	return id
}

func (s *shops) install(player, parcel, key string) (int, map[string]any) {
	s.Helper()
	return call(s.T, s.handler, player, "POST", "/v1/shops", fmt.Sprintf(`{"parcelId":%q}`, parcel), "Idempotency-Key", key)
}

func (s *shops) place(player, shop string, shelf int, item string, price, quantity int, key string) (int, map[string]any) {
	s.Helper()
	return call(s.T, s.handler, player, "POST", "/v1/shops/"+shop+"/displays",
		fmt.Sprintf(`{"shelf":%d,"item":%q,"unitPrice":%d,"quantity":%d}`, shelf, item, price, quantity), "Idempotency-Key", key)
}

func (s *shops) withdraw(player, display string) (int, map[string]any) {
	s.Helper()
	return call(s.T, s.handler, player, "POST", "/v1/displays/"+display+"/withdrawal", "")
}

func (s *shops) mustInstall(player string) (shop, parcel string) {
	s.Helper()
	parcel = s.parcel(player, "business")
	code, body := s.install(player, parcel, newID())
	if code != 202 || body["status"] != "pending" || body["price"] != 200.0 {
		s.Fatalf("install = %d %v", code, body)
	}
	return body["id"].(string), parcel
}

func (s *shops) readyShop(player string) string {
	s.Helper()
	id, _ := s.mustInstall(player)
	if err := s.handle(result("wallet.hold_placed", id)); err != nil {
		s.Fatal(err)
	}
	return id
}

func (s *shops) mustPlace(player, shop string, shelf int, item string, price, quantity int) string {
	s.Helper()
	code, body := s.place(player, shop, shelf, item, price, quantity, newID())
	if code != 202 || body["status"] != "reserving" {
		s.Fatalf("place = %d %v", code, body)
	}
	return body["id"].(string)
}

func (s *shops) openDisplay(player, shop string, shelf int, item string, price, quantity int) string {
	s.Helper()
	id := s.mustPlace(player, shop, shelf, item, price, quantity)
	if err := s.handle(result("inventory.reservation_placed", id)); err != nil {
		s.Fatal(err)
	}
	return id
}

func (s *shops) visit(want int) {
	s.Helper()
	if n, err := s.service.ReceiveVisitors(s.Context()); err != nil || n != want {
		s.Fatalf("visitors bought from %d displays, %v; want %d", n, err, want)
	}
}

func (s *shops) resend(want int) {
	s.Helper()
	if n, err := s.service.ResendStalled(s.Context()); err != nil || n != want {
		s.Fatalf("resent %d, %v; want %d", n, err, want)
	}
}

func (s *shops) list(player string) []any {
	s.Helper()
	code, body := call(s.T, s.handler, player, "GET", "/v1/shops", "")
	list, ok := body["shops"].([]any)
	if code != 200 || !ok || body["price"] != 200.0 || body["shelves"] != 3.0 || body["dailyDemand"] != 5.0 {
		s.Fatalf("shops = %d %v", code, body)
	}
	return list
}

// expectShelf は、最初の店舗のi番目に見える陳列を確かめる。
func (s *shops) expectShelf(player string, i int, id, status string, remaining float64) {
	s.Helper()
	displays := s.list(player)[0].(map[string]any)["displays"].([]any)
	if len(displays) <= i {
		s.Fatalf("displays = %v", displays)
	}
	if d := displays[i].(map[string]any); d["id"] != id || d["status"] != status || d["remaining"] != remaining {
		s.Fatalf("display = %v, want %s %s with %v remaining", d, id, status, remaining)
	}
}

func (s *shops) lastSale(display string) (id string) {
	s.Helper()
	if err := s.pool.QueryRow(s.Context(), "SELECT id::text FROM sales WHERE display_id = $1 ORDER BY id DESC LIMIT 1", display).Scan(&id); err != nil {
		s.Fatal(err)
	}
	return id
}

func (s *shops) expectRequests(eventType, id string, want int) {
	s.Helper()
	if n := count(s.T, s.pool, "SELECT count(*) FROM outbox WHERE envelope->>'eventType' = $1 AND aggregate_id = $2", eventType+".v1", id); n != want {
		s.Fatalf("%s = %d, want %d", eventType, n, want)
	}
}

func (s *shops) expectData(eventType, data string) {
	s.Helper()
	if n := count(s.T, s.pool, "SELECT count(*) FROM outbox WHERE envelope->>'eventType' = $1 AND envelope->'data' = $2::jsonb", eventType+".v1", data); n != 1 {
		s.Errorf("%s with %s = %d, want 1", eventType, data, n)
	}
}

func (s *shops) expectError(name string, wantStatus int, wantCode string, status int, body map[string]any) {
	s.Helper()
	failure, _ := body["error"].(map[string]any)
	if status != wantStatus || failure["code"] != wantCode {
		s.Errorf("%s: %d %v, want %d %s", name, status, body, wantStatus, wantCode)
	}
}

func TestShop(t *testing.T) {
	s := newShops(t)
	shop, parcel := s.mustInstall("alice")
	code, body := s.place("alice", shop, 1, "bread", 40, 7, newID())
	s.expectError("代金の確保前", 409, "shop_not_ready", code, body)
	s.deliver(result("wallet.hold_placed", shop))
	s.expectRequests("wallet.settlement_requested", shop, 1)

	s.now = s.now.Add(30 * time.Minute)
	display := s.mustPlace("alice", shop, 2, "bread", 38, 7) // 支払いを待たずに使える
	s.deliver(result("wallet.hold_settled", shop))
	s.expectShelf("alice", 0, display, "reserving", 7)
	s.deliver(result("inventory.reservation_placed", display))
	if shop := s.list("alice")[0].(map[string]any); shop["parcelId"] != parcel || shop["status"] != "ready" {
		t.Fatalf("shop = %v", shop)
	}

	// 並べた日には売れず、日付が変わると5個まで売れる
	s.now = s.now.Add(30*time.Minute - time.Second)
	s.visit(0)
	s.now = s.now.Add(time.Second)
	s.visit(1)
	s.visit(0)
	s.expectShelf("alice", 0, display, "open", 2)
	first := s.lastSale(display)
	s.expectRequests("wallet.payout_requested", first, 0) // 出庫するまで代金を受け取らない
	s.deliver(issued(first, display))
	s.deliver(result("wallet.payout_completed", first))

	s.now = s.now.Add(time.Hour)
	s.visit(1)
	s.expectShelf("alice", 0, display, "open", 0) // 出庫を待つ間は棚を空けない
	last := s.lastSale(display)
	s.deliver(issued(last, display))
	s.expectShelf("alice", 0, display, "sold_out", 0)
	s.deliver(result("wallet.payout_completed", last))
	s.now = s.now.Add(time.Hour)
	s.visit(0)
	s.resend(0)

	s.expectData("wallet.hold_requested", `{"holdId": "`+shop+`", "payerId": "alice", "payee": {"kind": "operator"}, "amount": 200, "purpose": "shop_installation"}`)
	s.expectData("inventory.reservation_requested", `{"reservationId": "`+display+`", "ownerId": "alice", "item": "bread", "quantity": 7}`)
	s.expectData("inventory.reserved_issue_requested", `{"issueId": "`+first+`", "reservationId": "`+display+`", "quantity": 5}`)
	s.expectData("inventory.reserved_issue_requested", `{"issueId": "`+last+`", "reservationId": "`+display+`", "quantity": 2}`)
	s.expectData("wallet.payout_requested", `{"payoutId": "`+first+`", "payeeId": "alice", "amount": 190, "purpose": "shop_sale"}`)
	s.expectData("wallet.payout_requested", `{"payoutId": "`+last+`", "payeeId": "alice", "amount": 76, "purpose": "shop_sale"}`)
	if n := count(t, s.pool, "SELECT count(*) FROM sales WHERE status = 'completed'"); n != 2 {
		t.Fatalf("completed sales = %d, want 2", n)
	}

	// 完売した棚には、次の商品を並べられる
	next := s.mustPlace("alice", shop, 2, "flour", 22, 1)
	s.expectShelf("alice", 0, next, "reserving", 1)
}

func TestRejections(t *testing.T) {
	s := newShops(t)
	id, parcel := s.mustInstall("alice")
	s.deliver(result("wallet.hold_rejected", id))
	if shop := s.list("alice")[0].(map[string]any); shop["status"] != "cancelled" || shop["cancelReason"] != "insufficient_funds" {
		t.Fatalf("shop = %v", shop)
	}
	if err := s.handle(result("wallet.hold_placed", id)); !errors.Is(err, domain.ErrInvalidTransition) {
		t.Fatalf("got %v", err)
	}
	// やり直せて、一覧には新しい方だけが出る
	code, body := s.install("alice", parcel, newID())
	shop, _ := body["id"].(string)
	if list := s.list("alice"); code != 202 || len(list) != 1 || list[0].(map[string]any)["id"] != shop {
		t.Fatalf("install = %d %v, shops = %v", code, body, list)
	}
	s.deliver(result("wallet.hold_placed", shop))

	display := s.mustPlace("alice", shop, 1, "bread", 40, 5)
	s.deliver(result("inventory.reservation_rejected", display))
	s.expectShelf("alice", 0, display, "rejected", 5)
	s.now = s.now.Add(100 * time.Hour)
	s.visit(0)
	s.mustPlace("alice", shop, 1, "bread", 40, 1)
}

// 取り下げは、出庫待ちの販売が終わってから引当を解除する。
func TestWithdrawal(t *testing.T) {
	s := newShops(t)
	shop := s.readyShop("alice")
	display := s.mustPlace("alice", shop, 1, "bread", 40, 12)
	code, body := s.withdraw("alice", display)
	s.expectError("在庫の確認中", 409, "display_not_open", code, body)
	s.deliver(result("inventory.reservation_placed", display))
	code, body = s.withdraw("bob", display)
	s.expectError("ほかのプレイヤーの棚", 403, "not_owner", code, body)

	s.now = s.now.Add(time.Hour)
	s.visit(1)
	for range 2 {
		if code, body := s.withdraw("alice", display); code != 202 || body["status"] != "withdrawing" || body["remaining"] != 7.0 {
			t.Fatalf("withdraw = %d %v", code, body)
		}
	}
	s.expectRequests("inventory.release_requested", display, 0)
	code, body = s.place("alice", shop, 1, "bread", 40, 1, newID())
	s.expectError("取り下げ中の棚", 409, "shelf_occupied", code, body)

	// 日が過ぎても、もう売れない
	s.now = s.now.Add(time.Hour)
	s.visit(0)
	s.deliver(issued(s.lastSale(display), display))
	s.expectRequests("inventory.release_requested", display, 1)
	s.deliver(result("inventory.reservation_released", display))
	s.expectShelf("alice", 0, display, "withdrawn", 7)

	// 同じ日に並べ直しても、その日のうちには売れない
	again := s.openDisplay("alice", shop, 1, "bread", 40, 7)
	s.visit(0)
	if code, body := s.withdraw("alice", again); code != 202 {
		t.Fatalf("withdraw = %d %v", code, body)
	}
	s.expectRequests("inventory.release_requested", again, 1) // 売れていなければ、すぐに解除する
}

func TestRequests(t *testing.T) {
	s := newShops(t)
	field, others := s.parcel("alice", "farmland"), s.parcel("bob", "business")
	shop := s.readyShop("alice")
	used := newID()
	if code, body := s.place("alice", shop, 1, "bread", 40, 1, used); code != 202 {
		t.Fatalf("place = %d %v", code, body)
	}
	installed := newID()
	parcel := s.parcel("alice", "business")
	s.install("alice", parcel, installed)

	for _, tt := range []struct {
		name, parcel, key string
		status            int
		code              string
	}{
		{"農地", field, newID(), 409, "not_business"},
		{"ほかのプレイヤーの区画", others, newID(), 403, "not_owner"},
		{"知らない区画", newID(), newID(), 404, "parcel_not_found"},
		{"IDの形が違う", "x", newID(), 404, "parcel_not_found"},
		{"2つ目の設置", parcel, newID(), 409, "shop_exists"},
		{"キーの使い回し", field, installed, 422, "idempotency_key_reused"},
		{"キーがない", parcel, "", 400, "idempotency_key_required"},
	} {
		code, body := s.install("alice", tt.parcel, tt.key)
		s.expectError(tt.name, tt.status, tt.code, code, body)
	}
	for _, tt := range []struct {
		name, player, shop string
		shelf              int
		item               string
		price, quantity    int
		key                string
		status             int
		code               string
	}{
		{"使用中の棚", "alice", shop, 1, "bread", 40, 1, newID(), 409, "shelf_occupied"},
		{"ほかのプレイヤーの店舗", "bob", shop, 2, "bread", 40, 1, newID(), 403, "not_owner"},
		{"知らない店舗", "alice", newID(), 2, "bread", 40, 1, newID(), 404, "shop_not_found"},
		{"加工品でない", "alice", shop, 2, "wheat", 1, 1, newID(), 422, "unknown_goods"},
		{"基準価格を超える", "alice", shop, 2, "bread", 41, 1, newID(), 422, "price_too_high"},
		{"4つ目の棚", "alice", shop, 4, "bread", 40, 1, newID(), 422, "invalid_display"},
		{"0個", "alice", shop, 2, "bread", 40, 0, newID(), 422, "invalid_display"},
		{"キーの使い回し", "alice", shop, 1, "bread", 39, 1, used, 422, "idempotency_key_reused"},
	} {
		code, body := s.place(tt.player, tt.shop, tt.shelf, tt.item, tt.price, tt.quantity, tt.key)
		s.expectError(tt.name, tt.status, tt.code, code, body)
	}
	code, body := s.withdraw("alice", newID())
	s.expectError("知らない陳列", 404, "display_not_found", code, body)

	if alice, bob := s.list("alice"), s.list("bob"); len(alice) != 2 || len(bob) != 0 {
		t.Fatalf("alice sees %v, bob sees %v", alice, bob)
	}
	if _, body := call(t, s.handler, "alice", "GET", "/v1/goods", ""); len(body["goods"].([]any)) != 5 {
		t.Fatalf("goods = %v", body)
	}
}

// 同時に求めても、店舗も棚の商品も1つだけ。同じキーの再送には同じ結果を返す。
func TestConcurrentRequests(t *testing.T) {
	s := newShops(t)
	parcel := s.parcel("alice", "business")
	race := func(request func(key string) (int, map[string]any)) {
		t.Helper()
		var wg sync.WaitGroup
		same := newID()
		for i := range 20 {
			key := newID()
			if i%2 == 0 {
				key = same
			}
			wg.Go(func() {
				if code, body := request(key); code != 202 && code != 409 {
					t.Errorf("got %d %v", code, body)
				}
			})
		}
		wg.Wait()
	}
	race(func(key string) (int, map[string]any) { return s.install("alice", parcel, key) })
	if n := count(t, s.pool, "SELECT count(*) FROM shops"); n != 1 {
		t.Fatalf("shops = %d, want 1", n)
	}
	shop := s.list("alice")[0].(map[string]any)["id"].(string)
	s.deliver(result("wallet.hold_placed", shop))

	race(func(key string) (int, map[string]any) { return s.place("alice", shop, 1, "bread", 40, 5, key) })
	if n := count(t, s.pool, "SELECT count(*) FROM displays"); n != 1 {
		t.Fatalf("displays = %d, want 1", n)
	}
	if n := count(t, s.pool, "SELECT count(*) FROM outbox WHERE envelope->>'eventType' = 'inventory.reservation_requested.v1'"); n != 1 {
		t.Fatalf("requests = %d, want 1", n)
	}
}

// 停止している間に過ぎた日の分は、復旧後に1回だけ売れる。複数の処理が同時に探しても重ならない。
func TestVisitorsAfterDowntime(t *testing.T) {
	s := newShops(t)
	const displays = 120 // 1回にまとめて処理する件数を超える
	for i := range displays / 3 {
		player := fmt.Sprintf("p%d", i)
		shop := s.readyShop(player)
		for shelf := range 3 {
			s.openDisplay(player, shop, shelf+1, "bread", 40, 12)
		}
	}
	visitAll := func() {
		t.Helper()
		var wg sync.WaitGroup
		for range 4 {
			wg.Go(func() {
				if _, err := s.service.ReceiveVisitors(t.Context()); err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
	}
	s.now = s.now.Add(2 * time.Hour)
	visitAll()
	if n := count(t, s.pool, "SELECT count(*) FROM sales WHERE quantity = 10 AND total = 400"); n != displays {
		t.Fatalf("sales = %d, want %d", n, displays)
	}
	s.now = s.now.Add(100 * time.Hour)
	visitAll()
	if n := count(t, s.pool, "SELECT count(*) FROM sales WHERE quantity = 2"); n != displays {
		t.Fatalf("last sales = %d, want %d", n, displays)
	}
	if n := count(t, s.pool, "SELECT count(*) FROM outbox WHERE envelope->>'eventType' = 'inventory.reserved_issue_requested.v1'"); n != 2*displays {
		t.Fatalf("requests = %d, want %d", n, 2*displays)
	}
}

// 販売、出庫の結果、取り下げが重なっても、待ち合わずに終わり、引当を1回だけ解除する。
func TestConcurrentSalesAndWithdrawal(t *testing.T) {
	s := newShops(t)
	var ids []string
	for i := range 10 {
		player := fmt.Sprintf("p%d", i)
		ids = append(ids, s.openDisplay(player, s.readyShop(player), 1, "bread", 40, 100))
	}
	s.now = s.now.Add(time.Hour)
	s.visit(len(ids))
	sales := map[string]string{}
	for _, id := range ids {
		sales[id] = s.lastSale(id)
	}
	s.now = s.now.Add(time.Hour)
	var wg sync.WaitGroup
	for i, id := range ids {
		wg.Go(func() {
			if err := s.handle(issued(sales[id], id)); err != nil {
				t.Error(err)
			}
		})
		wg.Go(func() {
			if code, body := s.withdraw(fmt.Sprintf("p%d", i), id); code != 202 {
				t.Errorf("withdraw = %d %v", code, body)
			}
		})
		wg.Go(func() {
			if _, err := s.service.ReceiveVisitors(t.Context()); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	for _, id := range ids {
		if err := s.handle(issued(s.lastSale(id), id)); err != nil { // 取り下げの前に売れた分
			t.Fatal(err)
		}
		s.expectRequests("inventory.release_requested", id, 1)
	}
}

func TestResendStalled(t *testing.T) {
	s := newShops(t)
	wait := func() {
		t.Helper()
		s.resend(0) // 依頼した直後は待つ
		s.now = s.now.Add(application.StalledAfter)
		s.resend(1)
		s.resend(0)
	}
	shop, _ := s.mustInstall("alice")
	wait()
	s.expectRequests("wallet.hold_requested", shop, 2)
	s.deliver(result("wallet.hold_placed", shop))
	wait()
	s.expectRequests("wallet.settlement_requested", shop, 2)
	s.deliver(result("wallet.hold_settled", shop))

	display := s.mustPlace("alice", shop, 1, "bread", 40, 12)
	wait()
	s.expectRequests("inventory.reservation_requested", display, 2)
	s.deliver(result("inventory.reservation_placed", display))
	s.now = s.now.Add(time.Hour)
	s.resend(0) // 販売中は何も依頼しない
	s.visit(1)
	sale := s.lastSale(display)
	s.withdraw("alice", display)
	wait() // 出庫だけを再送し、解除はまだ依頼しない
	s.expectRequests("inventory.reserved_issue_requested", display, 2)
	s.expectRequests("inventory.release_requested", display, 0)
	s.deliver(issued(sale, display))
	s.now = s.now.Add(application.StalledAfter)
	s.resend(2)
	s.expectRequests("wallet.payout_requested", sale, 2)
	s.expectRequests("inventory.release_requested", display, 2)
	s.deliver(result("wallet.payout_completed", sale))
	s.deliver(result("inventory.reservation_released", display))
	s.now = s.now.Add(time.Hour)
	s.resend(0)
}

func TestEventsFromOthers(t *testing.T) {
	s := newShops(t)
	for _, name := range []string{"wallet.hold_placed", "wallet.hold_rejected", "wallet.hold_settled", "wallet.payout_completed",
		"inventory.reservation_placed", "inventory.reservation_rejected", "inventory.reservation_released"} {
		s.deliver(result(name, newID()))
	}
	s.deliver(issued(newID(), newID()))
	// 古い通知で、新しい所有者と用途を上書きしない。同じ版の再通知でも変わらない
	id := newID()
	for _, data := range []string{`"ownerId":"alice","use":"business","version":2`, `"ownerId":"bob","use":"farmland","version":1`, `"ownerId":"alice","use":"business","version":2`} {
		if err := s.handle(newEvent("land.parcel_owner_changed", `{"parcelId":%q,`+data+`}`, id)); err != nil {
			t.Fatal(err)
		}
	}
	if code, body := s.install("alice", id, newID()); code != 202 {
		t.Fatalf("install = %d %v", code, body)
	}
}

func TestDatabaseConstraints(t *testing.T) {
	s := newShops(t)
	display := s.openDisplay("alice", s.readyShop("alice"), 1, "bread", 40, 10)
	s.now = s.now.Add(time.Hour)
	s.visit(1)
	for name, statement := range map[string]string{
		"負の残り":       "UPDATE displays SET remaining = -1",
		"並べた数を超える残り": "UPDATE displays SET remaining = 11",
		"同じ日の2回目の販売": "INSERT INTO sales SELECT gen_random_uuid(), display_id, player_id, quantity, total, date, status, requested_at FROM sales",
	} {
		if _, err := s.pool.Exec(t.Context(), statement); err == nil {
			t.Errorf("%s is allowed for %s", name, display)
		}
	}
}

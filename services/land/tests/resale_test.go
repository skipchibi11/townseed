//go:build integration

package tests

import (
	"fmt"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/townseed/townseed/services/land/internal/application"
)

// own は、playerが購入済みの区画を返す。
func (l *land) own(player string, x, y int, use string) (parcel string) {
	l.Helper()
	parcel = l.parcelAt(x, y)
	code, body := l.buyWith(player, parcel, uuid.New().String(), fmt.Sprintf(`{"use":%q}`, use))
	if code != 202 {
		l.Fatalf("purchase = %d %v", code, body)
	}
	id := body["id"].(string)
	l.deliver(walletEvent("hold_placed", id), walletEvent("hold_settled", id))
	return parcel
}

func (l *land) offer(player, parcel string, price int) (int, map[string]any) {
	l.Helper()
	return call(l.T, l.handler, player, "PUT", "/v1/parcels/"+parcel+"/asking-price", fmt.Sprintf(`{"price":%d}`, price))
}

func (l *land) withdraw(player, parcel string) (int, map[string]any) {
	l.Helper()
	return call(l.T, l.handler, player, "DELETE", "/v1/parcels/"+parcel+"/asking-price", "")
}

func (l *land) buyback(player, parcel, key string) (int, map[string]any) {
	l.Helper()
	return call(l.T, l.handler, player, "POST", "/v1/parcels/"+parcel+"/buybacks", "", "Idempotency-Key", key)
}

// expect は、応答のステータスとエラーのコードを確認する。
func (l *land) expect(name string, code int, body map[string]any, status int, want string) {
	l.Helper()
	failure, _ := body["error"].(map[string]any)
	if got, _ := failure["code"].(string); code != status || got != want {
		l.Errorf("%s: %d %v, want %d %s", name, code, body, status, want)
	}
}

// resell は、売り出し中の区画の購入を始める。
func (l *land) resell(buyer, parcel string, price int) (purchase string) {
	l.Helper()
	code, body := l.buyWith(buyer, parcel, uuid.New().String(), fmt.Sprintf(`{"price":%d}`, price))
	if code != 202 || body["status"] != "preparing" || body["price"] != float64(price) {
		l.Fatalf("resale = %d %v", code, body)
	}
	return body["id"].(string)
}

func checked(service, purchase string, inUse bool) application.InboundEvent {
	return application.InboundEvent{ID: uuid.New().String(), Type: service + ".transfer_checked.v1",
		Data: fmt.Appendf(nil, `{"purchaseId":%q,"parcelId":%q,"inUse":%t}`, purchase, uuid.New().String(), inUse)}
}

// expectData は、その内容のイベントが1件だけあることを確認する。
func (l *land) expectData(eventType, data string) {
	l.Helper()
	if n := count(l.T, l.pool, "SELECT count(*) FROM outbox WHERE envelope->>'eventType' = $1 AND envelope->'data' = $2::jsonb", eventType, data); n != 1 {
		l.Fatalf("%s %s = %d, want 1", eventType, data, n)
	}
}

func (l *land) version(parcel string) int {
	l.Helper()
	return count(l.T, l.pool, "SELECT version::int FROM parcels WHERE id = $1", parcel)
}

func TestResale(t *testing.T) {
	l := newLand(t)
	parcel := l.own("alice", 9, 0, "farmland")
	code, body := l.offer("alice", parcel, 700)
	resale, _ := body["resale"].(map[string]any)
	if code != 200 || body["price"] != nil || resale["askingPrice"] != 700.0 || resale["buybackPrice"] != 250.0 || resale["inProgress"] != false {
		t.Fatalf("offer = %d %v", code, body)
	}
	l.expectParcel("bob", parcel, "other", true)
	_, all := call(t, l.handler, "bob", "GET", "/v1/parcels", "")
	for _, item := range all["parcels"].([]any) {
		if p := item.(map[string]any); p["resale"] != nil {
			t.Fatalf("bob sees the seller's data: %v", p)
		}
	}

	key := func() string { return uuid.New().String() }
	code, body = l.buyWith("bob", parcel, key(), `{"price":699}`)
	l.expect("古い価格", code, body, 409, "price_changed")
	code, body = l.buyWith("bob", parcel, key(), `{"use":"farmland"}`)
	l.expect("価格なし", code, body, 409, "price_changed")
	code, body = l.buyWith("alice", parcel, key(), `{"price":700}`)
	l.expect("自分の区画", code, body, 409, "parcel_owned")

	id := l.resell("bob", parcel, 700)
	l.expectData("land.transfer_requested.v1", fmt.Sprintf(`{"purchaseId":%q,"parcelId":%q,"version":2}`, id, parcel))
	l.expectEvents("wallet.hold_requested.v1", id, 0)
	l.expectParcel("carol", parcel, "other", false)
	if code, _ := call(t, l.handler, "alice", "GET", "/v1/purchases/"+id, ""); code != 404 {
		t.Fatalf("the seller sees the purchase: %d", code)
	}
	// 手続きが始まると、取り下げも価格の変更も買い取りもできない
	code, body = l.withdraw("alice", parcel)
	l.expect("取り下げ", code, body, 409, "parcel_in_purchase")
	code, body = l.offer("alice", parcel, 900)
	l.expect("価格の変更", code, body, 409, "parcel_in_purchase")
	code, body = l.buyback("alice", parcel, key())
	l.expect("買い取り", code, body, 409, "parcel_in_purchase")

	l.deliver(checked("shop", id, true)) // 農地では、店舗の答えを待たない
	l.expectPurchase("bob", id, "preparing", nil)
	l.deliver(checked("farm", id, false), checked("farm", id, false))
	l.expectPurchase("bob", id, "pending", nil)
	l.expectEvents("wallet.hold_requested.v1", id, 1)
	l.expectData("wallet.hold_requested.v1", fmt.Sprintf(
		`{"holdId":%q,"payerId":"bob","payee":{"kind":"player","playerId":"alice"},"amount":700,"purpose":"parcel_sale"}`, id))

	l.deliver(walletEvent("hold_placed", id), walletEvent("hold_placed", id))
	l.expectParcel("bob", parcel, "mine", false)
	l.expectParcel("alice", parcel, "other", false)
	l.expectData("land.parcel_owner_changed.v1", fmt.Sprintf(`{"parcelId":%q,"ownerId":"bob","use":"farmland","version":3}`, parcel))
	l.expectEvents("wallet.settlement_requested.v1", id, 1)
	l.deliver(checked("farm", id, true)) // 遅れて届いた答えでは戻らない
	l.deliver(walletEvent("hold_settled", id))
	l.expectPurchase("bob", id, "completed", nil)
	l.expectEvents("land.transfer_cancelled.v1", parcel, 0)

	// 買った区画は、また売れる
	if code, body := l.offer("bob", parcel, 1); code != 200 {
		t.Fatalf("second offer = %d %v", code, body)
	}
	next := l.resell("carol", parcel, 1)
	l.deliver(checked("farm", next, false), walletEvent("hold_placed", next))
	l.expectParcel("carol", parcel, "mine", false)
}

// 使用中か残高不足なら取り消し、止めた区画を戻す。売り出しは残る。
func TestCancelledResale(t *testing.T) {
	l := newLand(t)
	parcel := l.own("alice", 9, 0, "business")
	l.offer("alice", parcel, 700)

	inUse := l.resell("bob", parcel, 700)
	l.deliver(checked("production", inUse, false), checked("shop", inUse, true), checked("shop", inUse, true))
	l.expectPurchase("bob", inUse, "cancelled", "in_use")
	l.expectEvents("wallet.hold_requested.v1", inUse, 0)
	l.expectData("land.transfer_cancelled.v1", fmt.Sprintf(`{"purchaseId":%q,"parcelId":%q,"version":3}`, inUse, parcel))
	l.expectParcel("bob", parcel, "other", true)

	poor := l.resell("bob", parcel, 700)
	l.deliver(checked("shop", poor, false))
	l.expectPurchase("bob", poor, "preparing", nil) // 加工場の答えも待つ
	l.deliver(checked("production", poor, false), walletEvent("hold_rejected", poor), walletEvent("hold_rejected", poor))
	l.expectPurchase("bob", poor, "cancelled", "insufficient_funds")
	l.expectData("land.transfer_cancelled.v1", fmt.Sprintf(`{"purchaseId":%q,"parcelId":%q,"version":5}`, poor, parcel))
	l.expectParcel("alice", parcel, "mine", false)
	l.expectParcel("bob", parcel, "other", true)

	if code, body := l.withdraw("alice", parcel); code != 200 || body["resale"].(map[string]any)["askingPrice"] != nil {
		t.Fatalf("withdrawal = %d %v", code, body)
	}
	l.expectParcel("bob", parcel, "other", false)
}

func TestBuyback(t *testing.T) {
	l := newLand(t)
	parcel, key := l.own("alice", 9, 0, "farmland"), uuid.New().String()
	l.offer("alice", parcel, 700)
	var id string
	for range 2 { // 同じキーの再送には、同じ買い取りを返す
		code, body := l.buyback("alice", parcel, key)
		if code != 202 || body["status"] != "preparing" || body["price"] != 250.0 || (id != "" && body["id"] != id) {
			t.Fatalf("buyback = %d %v", code, body)
		}
		id = body["id"].(string)
	}
	code, body := l.buyback("alice", l.own("alice", 9, 1, "farmland"), key)
	l.expect("キーの使い回し", code, body, 422, "idempotency_key_reused")

	l.deliver(checked("farm", id, false), checked("farm", id, false))
	l.expectPurchase("alice", id, "paying", nil)
	l.expectParcel("alice", parcel, "none", true)
	l.expectData("land.parcel_owner_changed.v1", fmt.Sprintf(`{"parcelId":%q,"ownerId":null,"use":null,"version":3}`, parcel))
	l.expectEvents("wallet.hold_requested.v1", id, 0)
	l.expectData("wallet.payout_requested.v1", fmt.Sprintf(`{"payoutId":%q,"payeeId":"alice","amount":250,"purpose":"parcel_buyback"}`, id))

	// 次の買い手は、用途を選び直して500シードで買う。前の支払いが終わるのを待たない
	code, body = l.buyWith("bob", parcel, uuid.New().String(), `{"use":"business"}`)
	if code != 202 || body["price"] != 500.0 {
		t.Fatalf("purchase = %d %v", code, body)
	}
	l.deliver(walletEvent("hold_placed", body["id"].(string)))
	l.expectParcel("bob", parcel, "mine", false)

	paid := application.InboundEvent{ID: uuid.New().String(), Type: "wallet.payout_completed.v1", Data: fmt.Appendf(nil, `{"payoutId":%q}`, id)}
	other := application.InboundEvent{ID: uuid.New().String(), Type: "wallet.payout_completed.v1", Data: fmt.Appendf(nil, `{"payoutId":%q}`, uuid.New().String())}
	l.deliver(paid, other)
	l.expectPurchase("alice", id, "completed", nil)
}

func TestSellRequests(t *testing.T) {
	l := newLand(t)
	if err := l.service.HandleEvent(t.Context(), registered("alice")); err != nil {
		t.Fatal(err)
	}
	var starter string
	if err := l.pool.QueryRow(t.Context(), "SELECT id::text FROM parcels WHERE owner_id = 'alice'").Scan(&starter); err != nil {
		t.Fatal(err)
	}
	bought := l.own("alice", 9, 0, "farmland")
	for _, tt := range []struct {
		name, player, parcel string
		status               int
		code                 string
	}{
		{"初期区画", "alice", starter, 409, "parcel_not_sellable"},
		{"ほかの人の区画", "bob", bought, 403, "not_owner"},
		{"所有者のいない区画", "alice", l.parcelAt(9, 1), 403, "not_owner"},
		{"存在しない区画", "alice", uuid.New().String(), 404, "parcel_not_found"},
	} {
		code, body := l.offer(tt.player, tt.parcel, 100)
		l.expect(tt.name+"を売り出す", code, body, tt.status, tt.code)
		code, body = l.withdraw(tt.player, tt.parcel)
		l.expect(tt.name+"を取り下げる", code, body, tt.status, tt.code)
		code, body = l.buyback(tt.player, tt.parcel, uuid.New().String())
		l.expect(tt.name+"の買い取り", code, body, tt.status, tt.code)
	}
	code, body := l.offer("alice", bought, 0)
	l.expect("0シード", code, body, 422, "invalid_price")
	code, body = l.buyback("alice", bought, "")
	l.expect("キーがない", code, body, 400, "idempotency_key_required")

	// 初期区画の売り出しは、DBの制約でも防ぐ
	if _, err := l.pool.Exec(t.Context(), "UPDATE parcels SET asking_price = 1 WHERE id = $1", starter); err == nil {
		t.Error("the database accepted an offer of a starter parcel")
	}
}

// 購入、取り下げ、買い取りが同時に届いても、始まる手続きは多くても1つで、版は食い違わない。
func TestConcurrentSales(t *testing.T) {
	l := newLand(t)
	parcel := l.own("alice", 9, 0, "farmland")
	l.offer("alice", parcel, 700)
	before := l.version(parcel)
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			if code, body := l.buyWith(fmt.Sprintf("p%d", i), parcel, uuid.New().String(), `{"price":700}`); code != 202 && code != 409 {
				t.Errorf("purchase = %d %v", code, body)
			}
		})
		wg.Go(func() {
			if code, body := l.buyback("alice", parcel, uuid.New().String()); code != 202 && code != 409 {
				t.Errorf("buyback = %d %v", code, body)
			}
		})
		wg.Go(func() {
			if code, body := l.offer("alice", parcel, 700); code != 200 && code != 409 {
				t.Errorf("offer = %d %v", code, body)
			}
		})
	}
	wg.Wait()
	l.expectEvents("land.transfer_requested.v1", parcel, 1)
	if n := count(t, l.pool, "SELECT count(*) FROM parcel_purchases WHERE status = 'preparing'"); n != 1 || l.version(parcel) != before+1 {
		t.Fatalf("purchases = %d, version = %d", n, l.version(parcel))
	}
}

func TestResendStalledSales(t *testing.T) {
	l := newLand(t)
	parcel := l.own("alice", 9, 0, "farmland")
	resend := func(want int) {
		t.Helper()
		l.now = l.now.Add(application.StalledAfter)
		if n, err := l.service.ResendStalledPurchases(t.Context()); err != nil || n != want {
			t.Fatalf("resent %d, %v; want %d", n, err, want)
		}
	}
	_, body := l.buyback("alice", parcel, uuid.New().String())
	id := body["id"].(string)
	resend(1)
	// 再送しても同じ版を使う
	if n := count(t, l.pool, `SELECT count(*) FROM outbox WHERE envelope->>'eventType' = 'land.transfer_requested.v1'
		AND envelope->'data'->>'purchaseId' = $1 AND envelope->'data'->>'version' = '2'`, id); n != 2 {
		t.Fatalf("requests = %d, want 2", n)
	}
	l.deliver(checked("farm", id, false))
	resend(1)
	l.expectEvents("wallet.payout_requested.v1", id, 2)
	l.deliver(application.InboundEvent{ID: uuid.New().String(), Type: "wallet.payout_completed.v1", Data: fmt.Appendf(nil, `{"payoutId":%q}`, id)})
	l.now = l.now.Add(time.Hour)
	resend(0)
}

// 住宅地は、建築サービスだけの答えを待って売れる。買い取った後は、別の用途で買える。
func TestResidentialSales(t *testing.T) {
	l := newLand(t)
	parcel := l.own("alice", 9, 0, "residential")
	if code, body := l.offer("alice", parcel, 700); code != 200 {
		t.Fatalf("offer = %d %v", code, body)
	}
	purchase := l.resell("bob", parcel, 700)
	l.deliver(checked("farm", purchase, false), checked("shop", purchase, false))
	l.expectPurchase("bob", purchase, "preparing", nil)
	l.deliver(checked("building", purchase, false))
	l.expectPurchase("bob", purchase, "pending", nil)
	l.deliver(walletEvent("hold_placed", purchase), walletEvent("hold_settled", purchase))
	l.expectPurchase("bob", purchase, "completed", nil)

	code, body := l.buyback("bob", parcel, uuid.New().String())
	if code != 202 {
		t.Fatalf("buyback = %d %v", code, body)
	}
	id := body["id"].(string)
	l.deliver(checked("building", id, true)) // 建築中
	l.expectPurchase("bob", id, "cancelled", "in_use")
}

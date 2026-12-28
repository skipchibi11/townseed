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

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/townseed/townseed/services/land/internal/application"
	"github.com/townseed/townseed/services/land/internal/domain"
	"github.com/townseed/townseed/services/land/internal/infrastructure/persistence"
	httpapi "github.com/townseed/townseed/services/land/internal/presentation/http"
)

type land struct {
	*testing.T
	pool    *pgxpool.Pool
	service *application.Service
	handler http.Handler
	now     time.Time
}

func newLand(t *testing.T) *land {
	pool := openDatabase(t, "parcel_purchases, starter_grants, outbox, processed_events")
	if _, err := pool.Exec(t.Context(), "UPDATE parcels SET owner_id = NULL, land_use = NULL, asking_price = NULL, version = 0"); err != nil {
		t.Fatal(err)
	}
	epoch := time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)
	l := &land{T: t, pool: pool, now: epoch}
	l.service = application.NewService(persistence.NewStore(pool), func() time.Time { return l.now }, domain.Calendar{Epoch: epoch, Rate: 24})
	l.handler = httpapi.NewHandler(l.service, pool, authenticate, slog.New(slog.DiscardHandler))
	return l
}

func (l *land) parcelAt(x, y int) (id string) {
	l.Helper()
	if err := l.pool.QueryRow(l.Context(), "SELECT id::text FROM parcels WHERE x = $1 AND y = $2", x, y).Scan(&id); err != nil {
		l.Fatal(err)
	}
	return id
}

func (l *land) buy(player, parcel, key string) (int, map[string]any) {
	l.Helper()
	return l.buyWith(player, parcel, key, `{"use":"farmland"}`)
}

func (l *land) buyWith(player, parcel, key, body string) (int, map[string]any) {
	l.Helper()
	return call(l.T, l.handler, player, "POST", "/v1/parcels/"+parcel+"/purchases", body, "Idempotency-Key", key)
}

func (l *land) start(player, parcel string) (purchase string) {
	l.Helper()
	code, body := l.buy(player, parcel, uuid.New().String())
	if code != 202 || body["status"] != "pending" || body["price"] != 500.0 {
		l.Fatalf("purchase = %d %v", code, body)
	}
	return body["id"].(string)
}

func (l *land) expectPurchase(player, id, status string, reason any) {
	l.Helper()
	code, body := call(l.T, l.handler, player, "GET", "/v1/purchases/"+id, "")
	if code != 200 || body["status"] != status || body["cancelReason"] != reason {
		l.Fatalf("purchase = %d %v, want %s %v", code, body, status, reason)
	}
}

// expectParcel は、playerから見た所有の状態と、購入できるかを確認する。
func (l *land) expectParcel(player, parcel, ownership string, forSale bool) {
	l.Helper()
	_, body := call(l.T, l.handler, player, "GET", "/v1/parcels", "")
	for _, item := range body["parcels"].([]any) {
		p := item.(map[string]any)
		if p["id"] == parcel && (p["ownership"] != ownership || (p["price"] != nil) != forSale) {
			l.Fatalf("parcel = %v, want %s, for sale %v", p, ownership, forSale)
		}
	}
}

func (l *land) expectEvents(eventType, aggregate string, want int) {
	l.Helper()
	if n := count(l.T, l.pool, "SELECT count(*) FROM outbox WHERE envelope->>'eventType' = $1 AND aggregate_id = $2", eventType, aggregate); n != want {
		l.Fatalf("%s = %d, want %d", eventType, n, want)
	}
}

func walletEvent(name, hold string) application.InboundEvent {
	return application.InboundEvent{ID: uuid.New().String(), Type: "wallet." + name + ".v1",
		Data: fmt.Appendf(nil, `{"holdId":%q,"reason":"insufficient_funds"}`, hold)}
}

// deliver は、それぞれのイベントを同時に3回配信する。
func (l *land) deliver(events ...application.InboundEvent) {
	l.Helper()
	for _, event := range events {
		var wg sync.WaitGroup
		for range 3 {
			wg.Go(func() {
				if err := l.service.HandleEvent(l.Context(), event); err != nil {
					l.Errorf("%s: %v", event.Type, err)
				}
			})
		}
		wg.Wait()
	}
}

func TestPurchase(t *testing.T) {
	l := newLand(t)
	parcel := l.parcelAt(9, 0)
	l.expectParcel("alice", parcel, "none", true)
	id := l.start("alice", parcel)
	l.expectParcel("alice", parcel, "none", false)
	l.expectEvents("wallet.hold_requested.v1", id, 1)
	if code, _ := call(t, l.handler, "bob", "GET", "/v1/purchases/"+id, ""); code != 404 {
		t.Fatalf("bob sees alice's purchase: %d", code)
	}

	// 別のイベントとして結果が再送されても、所有者の変更と支払いの依頼は1回だけ
	l.deliver(walletEvent("hold_placed", id), walletEvent("hold_placed", id))
	l.expectPurchase("alice", id, "paying", nil)
	l.expectParcel("alice", parcel, "mine", false)
	l.expectParcel("bob", parcel, "other", false)
	l.expectEvents("land.parcel_owner_changed.v1", parcel, 1)
	l.expectEvents("wallet.settlement_requested.v1", id, 1)

	l.deliver(walletEvent("hold_settled", id), walletEvent("hold_settled", id), walletEvent("hold_placed", id))
	l.expectPurchase("alice", id, "completed", nil)

	// 終わった購入は取り消せない。ほかのサービスの確保は無視する
	if err := l.service.HandleEvent(t.Context(), walletEvent("hold_rejected", id)); !errors.Is(err, domain.ErrInvalidTransition) {
		t.Fatalf("got %v", err)
	}
	for _, name := range []string{"hold_placed", "hold_rejected", "hold_settled", "hold_released"} {
		l.deliver(walletEvent(name, uuid.New().String()))
	}
}

func TestRejectedPurchase(t *testing.T) {
	l := newLand(t)
	parcel := l.parcelAt(9, 0)
	id := l.start("alice", parcel)
	l.deliver(walletEvent("hold_rejected", id), walletEvent("hold_rejected", id))
	l.expectPurchase("alice", id, "cancelled", "insufficient_funds")
	l.expectParcel("alice", parcel, "none", true)

	// 取り消した区画は、ほかのプレイヤーが買える
	next := l.start("bob", parcel)
	l.deliver(walletEvent("hold_placed", next))
	l.expectParcel("bob", parcel, "mine", false)
}

func TestPurchaseRequests(t *testing.T) {
	l := newLand(t)
	if err := l.service.HandleEvent(t.Context(), registered("bob")); err != nil {
		t.Fatal(err)
	}
	parcel, key := l.parcelAt(9, 0), uuid.New().String()

	// 同じキーで同時に送っても、購入は1つだけ
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			if code, body := l.buy("alice", parcel, key); code != 202 {
				t.Errorf("purchase = %d %v", code, body)
			}
		})
	}
	wg.Wait()
	if n := count(t, l.pool, "SELECT count(*) FROM parcel_purchases"); n != 1 {
		t.Fatalf("purchases = %d, want 1", n)
	}

	for _, tt := range []struct {
		name, parcel, key string
		status            int
		code              string
	}{
		{"手続き中", parcel, uuid.New().String(), 409, "parcel_in_purchase"},
		{"川", l.parcelAt(8, 0), uuid.New().String(), 409, "parcel_not_for_sale"},
		{"初期付与用の空き区画", l.parcelAt(0, 0), uuid.New().String(), 409, "parcel_not_for_sale"},
		{"存在しない区画", uuid.New().String(), uuid.New().String(), 404, "parcel_not_found"},
		{"IDの形が違う", "x", uuid.New().String(), 404, "parcel_not_found"},
		{"キーの使い回し", l.parcelAt(9, 1), key, 422, "idempotency_key_reused"},
		{"キーがない", parcel, "", 400, "idempotency_key_required"},
	} {
		code, body := l.buy("alice", tt.parcel, tt.key)
		if failure, _ := body["error"].(map[string]any); code != tt.status || failure["code"] != tt.code {
			t.Errorf("%s: %d %v, want %d %s", tt.name, code, body, tt.status, tt.code)
		}
	}
}

// 選んだ用途は、引き渡すときに区画に付き、Farmなどへ伝わる。
func TestLandUse(t *testing.T) {
	l := newLand(t)
	useOf := func(parcel string) any {
		t.Helper()
		_, body := call(t, l.handler, "bob", "GET", "/v1/parcels", "")
		for _, item := range body["parcels"].([]any) {
			if p := item.(map[string]any); p["id"] == parcel {
				return p["use"]
			}
		}
		return "missing"
	}
	for y, use := range []string{"farmland", "business", "residential"} {
		parcel, key := l.parcelAt(9, y), uuid.New().String()
		code, body := l.buyWith("alice", parcel, key, fmt.Sprintf(`{"use":%q}`, use))
		if code != 202 || body["use"] != use || useOf(parcel) != nil {
			t.Fatalf("purchase = %d %v, parcel use = %v", code, body, useOf(parcel))
		}
		l.deliver(walletEvent("hold_placed", body["id"].(string)))
		if got := useOf(parcel); got != use {
			t.Fatalf("use = %v, want %s", got, use)
		}
		if n := count(t, l.pool, "SELECT count(*) FROM outbox WHERE aggregate_id = $1 AND envelope->'data'->>'use' = $2", parcel, use); n != 1 {
			t.Fatalf("events with %s = %d, want 1", use, n)
		}
	}

	parcel, key := l.parcelAt(9, 3), uuid.New().String()
	for _, tt := range []struct {
		body   string
		status int
		code   string
	}{
		{"", 400, "invalid_request"},
		{`{}`, 422, "unknown_land_use"},
		{`{"use":"industrial"}`, 422, "unknown_land_use"},
		{`{"use":"farmland"}`, 202, ""},
		{`{"use":"business"}`, 422, "idempotency_key_reused"}, // 受け付けた後に用途は変えられない
	} {
		code, body := l.buyWith("alice", parcel, key, tt.body)
		failure, _ := body["error"].(map[string]any)
		if got, _ := failure["code"].(string); code != tt.status || got != tt.code {
			t.Errorf("%q: %d %v, want %d %s", tt.body, code, body, tt.status, tt.code)
		}
	}
}

// 同じ区画を同時に買おうとしても、手続きを始められるのは1人だけ。
func TestConcurrentPurchases(t *testing.T) {
	l := newLand(t)
	parcel := l.parcelAt(9, 0)
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			if code, body := l.buy(fmt.Sprintf("p%d", i), parcel, uuid.New().String()); code != 202 && code != 409 {
				t.Errorf("purchase = %d %v", code, body)
			}
		})
	}
	wg.Wait()
	if n := count(t, l.pool, "SELECT count(*) FROM parcel_purchases"); n != 1 {
		t.Fatalf("purchases = %d, want 1", n)
	}
	if n := count(t, l.pool, "SELECT count(*) FROM outbox"); n != 1 {
		t.Fatalf("events = %d, want 1", n)
	}
}

func TestResendStalledPurchases(t *testing.T) {
	l := newLand(t)
	resend := func(want int) {
		t.Helper()
		if n, err := l.service.ResendStalledPurchases(t.Context()); err != nil || n != want {
			t.Fatalf("resent %d, %v; want %d", n, err, want)
		}
	}
	id := l.start("alice", l.parcelAt(9, 0))
	l.now = l.now.Add(application.StalledAfter - time.Second)
	resend(0)
	l.now = l.now.Add(time.Second)
	resend(1)
	resend(0) // 再送した直後は待つ
	l.expectEvents("wallet.hold_requested.v1", id, 2)

	l.deliver(walletEvent("hold_placed", id))
	resend(0)
	l.now = l.now.Add(application.StalledAfter)
	resend(1)
	l.expectEvents("wallet.settlement_requested.v1", id, 2)

	l.deliver(walletEvent("hold_settled", id))
	l.now = l.now.Add(time.Hour)
	resend(0)
}

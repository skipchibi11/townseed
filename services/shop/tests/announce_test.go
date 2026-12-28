//go:build integration

package tests

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/townseed/townseed/services/shop/internal/application"
	"github.com/townseed/townseed/services/shop/migrations"
)

// lastView は、最後に知らせた店舗の様子を返す。
func (s *shops) lastView(shop string) (event application.Event, view application.ShopView) {
	s.Helper()
	var envelope []byte
	if err := s.pool.QueryRow(s.Context(), `SELECT envelope FROM outbox WHERE envelope->>'eventType' = 'shop.shop_updated.v1' AND aggregate_id = $1
		ORDER BY (envelope->'data'->>'version')::bigint DESC LIMIT 1`, shop).Scan(&envelope); err != nil {
		s.Fatal(err)
	}
	event.Data = &view
	if err := json.Unmarshal(envelope, &event); err != nil {
		s.Fatal(err)
	}
	return event, view
}

// 全員の地図に見せる様子は、使えるようになった時と、見た目が変わった時だけ知らせる。
func TestAnnounceShops(t *testing.T) {
	s := newShops(t)
	shop, parcel := s.mustInstall("alice")
	cancelled, _ := s.mustInstall("bob")
	s.deliver(result("wallet.hold_rejected", cancelled))
	s.expectRequests("shop.shop_updated", shop, 0)
	s.expectRequests("shop.shop_updated", cancelled, 0)

	expect := func(version int, stocked bool, visits int) {
		t.Helper()
		s.expectRequests("shop.shop_updated", shop, version)
		s.expectData("shop.shop_updated", fmt.Sprintf(`{"shopId":%q,"parcelId":%q,"stocked":%t,"visits":%d,"version":%d}`, shop, parcel, stocked, visits, version))
	}
	s.deliver(result("wallet.hold_placed", shop))
	expect(1, false, 0)
	s.deliver(result("inventory.reservation_rejected", s.mustPlace("alice", shop, 1, "bread", 40, 5)))
	expect(1, false, 0)
	first := s.mustPlace("alice", shop, 1, "bread", 40, 5)
	s.deliver(result("inventory.reservation_placed", first))
	expect(2, true, 0)
	second := s.mustPlace("alice", shop, 2, "bread", 40, 50)
	s.deliver(result("inventory.reservation_placed", second))
	expect(3, true, 0)

	// 代金を確保できたときに、棚ごとに1回と数える
	s.buy("bread", 55)
	expect(3, true, 0)
	s.deliver(result("wallet.hold_placed", s.lastSale(first)))
	expect(4, true, 1)
	s.deliver(result("wallet.hold_rejected", s.lastSale(second)))
	expect(4, true, 1)
	s.buy("bread", 1)
	s.deliver(result("wallet.hold_placed", s.lastSale(second)))
	expect(5, true, 2)
	s.deliver(issued(s.lastSale(first), first))
	expect(6, true, 2)
	s.deliver(issued(s.lastSale(second), second))
	s.withdraw("alice", second)
	expect(6, true, 2)
	s.deliver(result("inventory.reservation_released", second))
	expect(7, false, 2)
	s.openDisplay("alice", shop, 3, "bread", 40, 5)
	expect(8, true, 2)

	// 後から加わったTownへの再通知は、通常の通知と同じ形で、使える店舗だけを知らせる
	before, want := s.lastView(shop)
	file, err := migrations.Files.ReadFile("00004_shop_versions.sql")
	if err != nil {
		t.Fatal(err)
	}
	up, down, _ := strings.Cut(string(file), "-- +goose Down")
	if _, err := s.pool.Exec(t.Context(), "DELETE FROM outbox;"+down+up); err != nil {
		t.Fatal(err)
	}
	if n := count(t, s.pool, "SELECT count(*) FROM outbox"); n != 1 {
		t.Fatalf("announcements = %d, want 1", n)
	}
	after, got := s.lastView(shop)
	if after.ID == before.ID || after.ID == "" || after.CorrelationID == "" || time.Since(after.OccurredAt).Abs() > time.Minute {
		t.Fatalf("got %+v", after)
	}
	want.Version, want.Visits = 1, 0
	if got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

// 同じ店舗の棚が同時に変わっても、待ち合わずに終わり、最後の通知が今の様子と一致する。
func TestConcurrentAnnouncements(t *testing.T) {
	s := newShops(t)
	var ids []string
	for i := range 8 {
		player := fmt.Sprintf("p%d", i)
		shop := s.readyShop(player)
		ids = append(ids, shop)
		for shelf := range 3 {
			s.openDisplay(player, shop, shelf+1, "bread", 40, 100)
		}
	}
	purchase := s.buy("bread", 2400)
	rows, err := s.pool.Query(t.Context(), "SELECT id::text, display_id::text FROM sales")
	if err != nil {
		t.Fatal(err)
	}
	sales, err := pgx.CollectRows(rows, pgx.RowToStructByPos[struct{ ID, Display string }])
	if err != nil || len(sales) != 24 {
		t.Fatalf("sales = %v, %v", sales, err)
	}
	together := func(event func(sale, display string) application.InboundEvent) {
		t.Helper()
		var wg sync.WaitGroup
		for _, sale := range sales {
			wg.Go(func() {
				if err := s.handle(event(sale.ID, sale.Display)); err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
	}
	together(func(sale, _ string) application.InboundEvent { return result("wallet.hold_placed", sale) })
	s.expectAnswer(purchase, 2400)
	s.expectRequests("shop.purchase_completed", purchase, 1)
	for _, shop := range ids {
		if _, view := s.lastView(shop); !view.Stocked || view.Visits != 3 {
			t.Errorf("view after the sales = %+v, want 3 visits", view)
		}
	}
	together(issued)
	for _, shop := range ids {
		if _, view := s.lastView(shop); view.Stocked || view.Visits != 3 {
			t.Errorf("last view = %+v, want 3 visits and empty shelves", view)
		}
	}
}

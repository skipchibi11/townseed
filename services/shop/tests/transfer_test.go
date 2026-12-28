//go:build integration

package tests

import (
	"fmt"
	"testing"
)

func (s *shops) transfer(name, purchase, parcel string, version int) {
	s.Helper()
	event := newEvent("land.transfer_"+name, `{"purchaseId":%q,"parcelId":%q,"version":%d}`, purchase, parcel, version)
	for range 2 {
		if err := s.handle(event); err != nil {
			s.Fatal(err)
		}
	}
}

func (s *shops) expectAnswers(purchase, parcel string, inUse bool, want int) {
	s.Helper()
	if n := count(s.T, s.pool, `SELECT count(*) FROM outbox WHERE envelope->>'eventType' = 'shop.transfer_checked.v1' AND aggregate_id = $1
		AND envelope->'data' = $2::jsonb`, parcel, fmt.Sprintf(`{"purchaseId":%q,"parcelId":%q,"inUse":%t}`, purchase, parcel, inUse)); n != want {
		s.Fatalf("answers with inUse %t = %d, want %d", inUse, n, want)
	}
}

func (s *shops) changeOwner(parcel, owner string, version int) {
	s.Helper()
	data := fmt.Sprintf(`{"parcelId":%q,"ownerId":%q,"use":"business","version":%d}`, parcel, owner, version)
	if owner == "" {
		data = fmt.Sprintf(`{"parcelId":%q,"ownerId":null,"use":null,"version":%d}`, parcel, version)
	}
	for range 2 {
		if err := s.handle(newEvent("land.parcel_owner_changed", "%s", data)); err != nil {
			s.Fatal(err)
		}
	}
}

// 売買の間は店舗を止め、棚に商品があれば断る。店舗は新しい所有者へ渡り、所有者がいなくなれば撤去する。
func TestTransfer(t *testing.T) {
	s := newShops(t)
	shop, parcel := s.mustInstall("alice")
	version := 1
	expectBusy := func(when string) {
		t.Helper()
		purchase := newID()
		s.transfer("requested", purchase, parcel, version+1)
		s.expectAnswers(purchase, parcel, true, 1)
		version += 2
		s.transfer("cancelled", purchase, parcel, version)
	}
	expectBusy("設置の途中")
	s.deliver(result("wallet.hold_placed", shop))
	s.deliver(result("wallet.hold_settled", shop))
	display := s.mustPlace("alice", shop, 1, "bread", 40, 5)
	expectBusy("引当の途中")
	s.deliver(result("inventory.reservation_placed", display))
	expectBusy("販売中")
	s.withdraw("alice", display)
	expectBusy("取り下げの途中")
	s.deliver(result("inventory.reservation_released", display))

	sale := newID()
	version++
	s.transfer("requested", sale, parcel, version)
	s.expectAnswers(sale, parcel, false, 1)
	code, body := s.place("alice", shop, 1, "bread", 40, 5, newID())
	if failure, _ := body["error"].(map[string]any); code != 409 || failure["code"] != "parcel_in_transfer" {
		t.Fatalf("place = %d %v", code, body)
	}

	// 買い手は同じ店舗を使える。売り手が並べた商品の記録は見えない
	version++
	s.changeOwner(parcel, "bob", version)
	shopsOf := func(player string) []any {
		t.Helper()
		_, body := call(t, s.handler, player, "GET", "/v1/shops", "")
		return body["shops"].([]any)
	}
	if mine := shopsOf("bob"); len(mine) != 1 || len(mine[0].(map[string]any)["displays"].([]any)) != 0 || len(shopsOf("alice")) != 0 {
		t.Fatalf("shops = %v", mine)
	}
	if code, _ := s.place("alice", shop, 1, "bread", 40, 5, newID()); code != 403 {
		t.Fatalf("the seller placed a display: %d", code)
	}
	next := s.mustPlace("bob", shop, 1, "bread", 40, 5)
	s.deliver(result("inventory.reservation_rejected", next))

	// 運営が買い取ると撤去し、Townに知らせる
	s.transfer("requested", newID(), parcel, version+1)
	s.changeOwner(parcel, "", version+2)
	if len(shopsOf("bob")) != 0 {
		t.Fatal("the shop remains")
	}
	s.deliver(result("wallet.hold_settled", shop))
	_, removed := s.lastView(shop)
	if !removed.Removed || removed.Stocked {
		t.Fatalf("last view = %+v", removed)
	}
	// 次の所有者が設置した店舗の版は、撤去より新しい
	s.changeOwner(parcel, "carol", version+3)
	code, body = s.install("carol", parcel, newID())
	if code != 202 {
		t.Fatalf("install = %d %v", code, body)
	}
	rebuilt := body["id"].(string)
	s.deliver(result("wallet.hold_placed", rebuilt))
	if _, view := s.lastView(rebuilt); view.Removed || view.Version != removed.Version+1 {
		t.Fatalf("got %+v, want version %d", view, removed.Version+1)
	}
}

//go:build integration

package tests

import (
	"fmt"
	"sync"
	"testing"
	"uuid"
)

// fill は、所有者のいない区画がleftだけ残るように、ほかのプレイヤーの区画にする。
func (l *land) fill(starter bool, left int) {
	l.Helper()
	if _, err := l.pool.Exec(l.Context(), `UPDATE parcels SET owner_id = 'someone', land_use = 'farmland' WHERE id IN
		(SELECT id FROM parcels WHERE starter = $1 AND owner_id IS NULL AND terrain = 'plain' ORDER BY y, x OFFSET $2)`, starter, left); err != nil {
		l.Fatal(err)
	}
}

func (l *land) expand() bool {
	l.Helper()
	expanded, err := l.service.ExpandTown(l.Context())
	if err != nil {
		l.Fatal(err)
	}
	return expanded
}

func TestTownExpansion(t *testing.T) {
	l := newLand(t)
	l.fill(true, 20)
	l.fill(false, 20)
	if l.expand() {
		t.Fatal("expanded with 20 parcels left")
	}

	// 登録で残りが19になると広がる。同時に確かめても1回だけ
	l.deliver(registered("alice"))
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() { l.expand() })
	}
	wg.Wait()
	if n := count(t, l.pool, "SELECT count(*) FROM parcels"); n != 16*24 {
		t.Fatalf("parcels = %d, want %d", n, 16*24)
	}
	l.expectData("land.town_expanded.v1", `{"starterParcels":192}`)
	if n := count(t, l.pool, "SELECT count(*) FROM parcels WHERE y >= 16 AND owner_id IS NULL AND (starter = (x < 8)) AND ((terrain = 'water') = (x = 8))"); n != 128 {
		t.Fatalf("new parcels = %d, want 128", n)
	}

	// 増えた区画は、購入にも付与にも使える
	l.own("alice", 9, 23, "business")
	l.fill(true, 0)
	if !l.expand() {
		t.Fatal("did not expand without starter parcels")
	}
	l.deliver(registered("bob"))

	// 販売用が少ないときも広がり、4回で止まる
	for _, want := range []bool{true, true, false} {
		l.fill(false, 19)
		if l.expand() != want {
			t.Fatalf("expanded = %t, want %t", !want, want)
		}
	}
	if n := count(t, l.pool, "SELECT count(*) FROM parcels WHERE starter"); n != 384 {
		t.Fatalf("starter parcels = %d, want 384", n)
	}

	// 起動時の通知は、今の数を知らせる
	if _, err := l.pool.Exec(t.Context(), "TRUNCATE outbox"); err != nil {
		t.Fatal(err)
	}
	if err := l.service.AnnounceTown(t.Context()); err != nil {
		t.Fatal(err)
	}
	l.expectData("land.town_expanded.v1", `{"starterParcels":384}`)
}

func TestHoldingLimit(t *testing.T) {
	l := newLand(t)
	l.deliver(registered("alice")) // 初期区画は数えない
	for y := range 8 {
		l.own("alice", 9, y, "farmland")
	}

	// 8区画を持つプレイヤーが、別々の5区画を同時に申し込んでも、2区画だけ受け付ける
	var mu sync.Mutex
	codes := map[int]int{}
	accepted := map[string]string{} // キーと区画
	var wg sync.WaitGroup
	for y := range 5 {
		parcel, key := l.parcelAt(10, y), uuid.New().String()
		wg.Go(func() {
			code, _ := l.buy("alice", parcel, key)
			mu.Lock()
			defer mu.Unlock()
			if codes[code]++; code == 202 {
				accepted[key] = parcel
			}
		})
	}
	wg.Wait()
	if codes[202] != 2 || codes[409] != 3 {
		t.Fatalf("responses = %v", codes)
	}
	code, body := l.buy("alice", l.parcelAt(11, 0), uuid.New().String())
	l.expect("上限を超える購入", code, body, 409, "parcel_limit_reached")
	// 上限に達した後の再送にも、最初の購入を返す
	for key, parcel := range accepted {
		if code, body := l.buy("alice", parcel, key); code != 202 {
			t.Fatalf("resent purchase = %d %v", code, body)
		}
	}

	// ほかのプレイヤーの区画も買えない。断られた区画は売り出し中のまま
	offered := l.own("bob", 12, 0, "farmland")
	l.offer("bob", offered, 300)
	code, body = l.buyWith("alice", offered, uuid.New().String(), `{"price":300}`)
	l.expect("上限を超える売買", code, body, 409, "parcel_limit_reached")
	l.resell("carol", offered, 300)

	// 売れば、また買える
	code, body = l.buyback("alice", l.parcelAt(9, 0), uuid.New().String())
	if code != 202 {
		t.Fatalf("buyback = %d %v", code, body)
	}
	id := body["id"].(string)
	l.deliver(checked("farm", id, false))
	l.start("alice", l.parcelAt(11, 0))

	_, body = call(t, l.handler, "alice", "GET", "/v1/parcels", "")
	if got := fmt.Sprint(body["holdings"]); got != "map[limit:10 purchased:7]" {
		t.Fatalf("holdings = %s", got)
	}
}

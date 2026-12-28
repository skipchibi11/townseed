//go:build integration

package tests

import (
	"fmt"
	"sync"
	"testing"
	"time"
)

func (p *production) transfer(name, purchase, parcel string, version int) {
	p.Helper()
	event := newEvent("land.transfer_"+name, `{"purchaseId":%q,"parcelId":%q,"version":%d}`, purchase, parcel, version)
	for range 2 {
		if err := p.handle(event); err != nil {
			p.Fatal(err)
		}
	}
}

func (p *production) expectAnswers(purchase, parcel string, inUse bool, want int) {
	p.Helper()
	if n := count(p.T, p.pool, `SELECT count(*) FROM outbox WHERE envelope->>'eventType' = 'production.transfer_checked.v1' AND aggregate_id = $1
		AND envelope->'data' = $2::jsonb`, parcel, fmt.Sprintf(`{"purchaseId":%q,"parcelId":%q,"inUse":%t}`, purchase, parcel, inUse)); n != want {
		p.Fatalf("answers with inUse %t = %d, want %d", inUse, n, want)
	}
}

func (p *production) changeOwner(parcel, owner string, version int) {
	p.Helper()
	data := fmt.Sprintf(`{"parcelId":%q,"ownerId":%q,"use":"business","version":%d}`, parcel, owner, version)
	if owner == "" {
		data = fmt.Sprintf(`{"parcelId":%q,"ownerId":null,"use":null,"version":%d}`, parcel, version)
	}
	for range 2 {
		if err := p.handle(newEvent("land.parcel_owner_changed", "%s", data)); err != nil {
			p.Fatal(err)
		}
	}
}

// 売買の間は加工場を止め、使用中なら断る。加工場は新しい所有者へ渡り、所有者がいなくなれば撤去する。
func TestTransfer(t *testing.T) {
	p := newProduction(t)
	workshop, parcel := p.mustInstall("alice")
	busy := newID()
	p.transfer("requested", busy, parcel, 2) // 設置の途中
	p.expectAnswers(busy, parcel, true, 1)
	p.transfer("cancelled", busy, parcel, 3)
	p.deliver("wallet.hold_placed", workshop)
	p.deliver("wallet.hold_settled", workshop)

	run := p.mustStart("alice", workshop, "flour", 1)
	for _, step := range []func(){
		func() {},
		func() { p.deliver("inventory.issue_completed", run) },
		func() { p.now = p.now.Add(time.Hour); p.finish(1) },
	} {
		step()
		busy := newID()
		p.transfer("requested", busy, parcel, 4)
		p.expectAnswers(busy, parcel, true, 1)
	}
	p.transfer("cancelled", newID(), parcel, 5)
	p.deliver("inventory.receipt_completed", run)

	sale := newID()
	p.transfer("requested", sale, parcel, 6)
	p.expectAnswers(sale, parcel, false, 1)
	code, body := p.start("alice", workshop, "flour", 1, newID())
	p.expectError("売買の手続き中", 409, "parcel_in_transfer", code, body)

	// 買い手は同じ加工場を使える。売り手の製造の記録は見えず、売り手だけが見られる
	p.changeOwner(parcel, "bob", 7)
	p.transfer("cancelled", sale, parcel, 6)
	if len(p.workshops("alice")) != 0 {
		t.Fatal("the seller still has the workshop")
	}
	mine := p.workshops("bob")
	if len(mine) != 1 || mine[0].(map[string]any)["id"] != workshop || mine[0].(map[string]any)["run"] != nil {
		t.Fatalf("workshops = %v", mine)
	}
	p.expectRun("alice", run, "completed")
	code, body = p.start("alice", workshop, "flour", 1, newID())
	p.expectError("売り手", 403, "not_owner", code, body)
	next := p.mustStart("bob", workshop, "flour", 1)
	p.expectRequests("inventory.issue_requested", next, 1)
	p.deliver("inventory.issue_rejected", next)

	// 運営が買い取ると撤去し、Townに知らせる。遅れて届いた結果では何も変わらない
	p.transfer("requested", newID(), parcel, 8)
	p.changeOwner(parcel, "", 9)
	if len(p.workshops("bob")) != 0 {
		t.Fatal("the workshop remains")
	}
	p.deliver("wallet.hold_settled", workshop)
	last := count(t, p.pool, "SELECT version::int FROM workshops WHERE id = $1", workshop)
	removed := fmt.Sprintf(`{"workshopId":%q,"parcelId":%q,"working":false,"removed":true,"version":%d}`, workshop, parcel, last)
	if n := count(t, p.pool, "SELECT count(*) FROM outbox WHERE envelope->'data' = $1::jsonb", removed); n != 1 {
		t.Fatalf("removals = %d, want 1", n)
	}

	// 次の所有者が設置した加工場の版は、撤去より新しい
	p.changeOwner(parcel, "carol", 10)
	code, body = p.install("carol", parcel, newID())
	if code != 202 {
		t.Fatalf("install = %d %v", code, body)
	}
	rebuilt := body["id"].(string)
	p.deliver("wallet.hold_placed", rebuilt)
	if version := count(t, p.pool, "SELECT version::int FROM workshops WHERE id = $1", rebuilt); version != last+1 {
		t.Fatalf("version after the removal = %d, want %d", version, last+1)
	}
	p.deliver("wallet.hold_settled", rebuilt)

	// 製造の開始と停止が同時に届いても、どちらか一方だけが通る
	version := 10
	for range 20 {
		purchase := newID()
		version++
		var wg sync.WaitGroup
		wg.Go(func() { code, body = p.start("carol", rebuilt, "flour", 1, newID()) })
		wg.Go(func() {
			if err := p.handle(newEvent("land.transfer_requested", `{"purchaseId":%q,"parcelId":%q,"version":%d}`, purchase, parcel, version)); err != nil {
				t.Error(err)
			}
		})
		wg.Wait()
		p.expectAnswers(purchase, parcel, code == 202, 1)
		if code == 202 {
			p.deliver("inventory.issue_rejected", body["id"].(string))
		}
		version++
		p.transfer("cancelled", purchase, parcel, version)
	}
}

// 前の所有者が代金不足で取り消した設置は、次の所有者には見えない。
func TestCancelledInstallationStaysWithTheSeller(t *testing.T) {
	p := newProduction(t)
	workshop, parcel := p.mustInstall("alice")
	p.deliver("wallet.hold_rejected", workshop)
	if len(p.workshops("alice")) != 1 {
		t.Fatal("alice cannot see the cancelled installation")
	}
	p.changeOwner(parcel, "bob", 2)
	if n := len(p.workshops("bob")); n != 0 {
		t.Fatalf("bob sees %d workshops", n)
	}
}

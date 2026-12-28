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

func stateEvent(eventType, format string, args ...any) application.InboundEvent {
	return application.InboundEvent{ID: uuid.New().String(), Type: eventType + ".v1", Data: fmt.Appendf(nil, format, args...)}
}

// rawState は、書式の%sにそのまま埋め込むJSONの一部。
type rawState string

func (l *land) updatePrices() {
	l.Helper()
	if err := l.service.UpdateReferencePrices(l.Context()); err != nil {
		l.Fatal(err)
	}
}

// expectPrices は、APIが返す参考地価と直近の売買価格を確かめる。
func (l *land) expectPrices(parcel string, reference, lastSale any) {
	l.Helper()
	_, body := call(l.T, l.handler, "visitor", "GET", "/v1/parcels", "")
	for _, p := range body["parcels"].([]any) {
		if p := p.(map[string]any); p["id"] == parcel {
			if p["referencePrice"] != reference || p["lastSalePrice"] != lastSale {
				l.Fatalf("prices = %v, %v; want %v, %v", p["referencePrice"], p["lastSalePrice"], reference, lastSale)
			}
			return
		}
	}
	l.Fatal("parcel is not found")
}

func (l *land) announcements() int {
	l.Helper()
	return count(l.T, l.pool, "SELECT count(*) FROM outbox WHERE envelope->>'eventType' = 'land.reference_prices_updated.v1'")
}

func TestReferencePrices(t *testing.T) {
	l := newLand(t)
	corner, center, riverside, river := l.parcelAt(15, 0), l.parcelAt(12, 5), l.parcelAt(9, 5), l.parcelAt(8, 5)
	l.expectPrices(center, nil, nil)

	// 同時に確かめても、1日に1回だけ計算して知らせる
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(l.updatePrices)
	}
	wg.Wait()
	l.expectPrices(center, 500.0, nil)
	l.expectPrices(riverside, 550.0, nil)
	l.expectPrices(river, nil, nil)
	if n := l.announcements(); n != 1 {
		t.Fatalf("announcements = %d, want 1", n)
	}
	if n := count(t, l.pool, `SELECT jsonb_array_length(envelope->'data'->'prices') FROM outbox WHERE envelope->>'eventType' = 'land.reference_prices_updated.v1'`); n != 240 {
		t.Fatalf("announced prices = %d, want 240", n)
	}

	// 設備と景観は、順序が入れ替わっても重複しても最も新しい様子を使い、次の日から反映する
	neighbor := l.parcelAt(13, 6)
	l.deliver(
		stateEvent("production.workshop_updated", `{"parcelId":%q,"working":true,"version":3}`, neighbor),
		stateEvent("production.workshop_updated", `{"parcelId":%q,"working":false,"removed":true,"version":2}`, neighbor),
		stateEvent("shop.shop_updated", `{"parcelId":%q,"stocked":false,"visits":0,"version":1}`, neighbor),
		stateEvent("town.landscape_updated", `{"stage":3,"version":8}`),
		stateEvent("town.landscape_updated", `{"stage":4,"version":7}`),
	)
	l.now = l.now.Add(time.Hour - time.Second)
	l.updatePrices()
	l.expectPrices(center, 500.0, nil)
	l.now = l.now.Add(time.Second)
	l.updatePrices()
	l.expectPrices(center, 650.0, nil) // 設備2つで10%、景観の3段階目で20%
	l.expectPrices(corner, 600.0, nil)
	l.expectPrices(neighbor, 600.0, nil) // 自分の設備は数えない

	// 撤去すると下がる。止まっていた間の日があっても、計算は1回だけ
	l.deliver(stateEvent("shop.shop_updated", `{"parcelId":%q,"stocked":false,"visits":0,"removed":true,"version":2}`, neighbor))
	l.now = l.now.Add(5 * time.Hour)
	l.updatePrices()
	l.updatePrices()
	l.expectPrices(center, 625.0, nil)
	if n := l.announcements(); n != 3 {
		t.Fatalf("announcements = %d, want 3", n)
	}

	// 住宅は、完成してから数え、撤去すると数えない
	for i, step := range []struct {
		state string
		want  float64
	}{{`"completed":false`, 625}, {`"completed":true`, 640}, {`"completed":false,"removed":true`, 625}} {
		l.deliver(stateEvent("building.house_updated", `{"parcelId":%q,%s,"version":`+fmt.Sprint(i+1)+`}`, l.parcelAt(11, 4), rawState(step.state)))
		l.now = l.now.Add(time.Hour)
		l.updatePrices()
		l.expectPrices(center, step.want, nil)
	}

	// 街が広がると、次の日を待たずに、増えた区画だけを計算する
	l.deliver(stateEvent("town.landscape_updated", `{"stage":1,"version":9}`))
	l.fill(false, 0)
	if !l.expand() {
		t.Fatal("did not expand")
	}
	l.updatePrices()
	l.expectPrices(l.parcelAt(9, 20), 550.0, nil)
	l.expectPrices(center, 625.0, nil)
	if n := count(t, l.pool, `SELECT jsonb_array_length(envelope->'data'->'prices') FROM outbox WHERE envelope->>'eventType' = 'land.reference_prices_updated.v1' ORDER BY id DESC LIMIT 1`); n != 120 {
		t.Fatalf("announced prices = %d, want 120", n)
	}

	for name, event := range map[string]application.InboundEvent{
		"版のない設備":  stateEvent("shop.shop_updated", `{"parcelId":%q}`, neighbor),
		"段階のない景観": stateEvent("town.landscape_updated", `{"version":10}`),
	} {
		if err := l.service.HandleEvent(t.Context(), event); err == nil {
			t.Errorf("%s is accepted", name)
		}
	}
}

// 直近の売買価格は、所有者が変わった取引だけで決まる。
func TestLastSalePrice(t *testing.T) {
	l := newLand(t)
	l.updatePrices()
	parcel := l.own("alice", 12, 5, "farmland")
	l.expectPrices(parcel, 500.0, 500.0)

	l.offer("alice", parcel, 800)
	cancelled := l.resell("bob", parcel, 800)
	l.deliver(checked("farm", cancelled, true))
	l.expectPrices(parcel, 500.0, 500.0)

	sold := l.resell("bob", parcel, 800)
	l.deliver(checked("farm", sold, false))
	l.expectPrices(parcel, 500.0, 500.0) // 代金を確保するまでは変わらない
	l.deliver(walletEvent("hold_placed", sold))
	l.expectPrices(parcel, 500.0, 800.0)
	l.deliver(walletEvent("hold_settled", sold))

	_, body := l.buyback("bob", parcel, uuid.New().String())
	l.deliver(checked("farm", body["id"].(string), false))
	l.expectPrices(parcel, 500.0, 250.0)
}

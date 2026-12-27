package domain

import (
	"errors"
	"math"
	"testing"
	"time"
)

func TestInstallShop(t *testing.T) {
	business := Parcel{ID: "p", Owner: "alice", Business: true}
	if shop, err := business.InstallShop("s", "alice"); err != nil || shop != (Shop{ID: "s", Parcel: "p", Owner: "alice", Price: 200, Status: ShopPending}) {
		t.Fatalf("got %+v, %v", shop, err)
	}
	if _, err := business.InstallShop("s", "bob"); !errors.Is(err, ErrNotOwner) {
		t.Fatalf("others: %v", err)
	}
	if _, err := (Parcel{ID: "p", Owner: "alice"}).InstallShop("s", "alice"); !errors.Is(err, ErrNotBusiness) {
		t.Fatalf("farmland: %v", err)
	}
}

func TestPlace(t *testing.T) {
	for _, tt := range []struct {
		name     string
		status   ShopStatus
		player   PlayerID
		shelf    int64
		item     ItemID
		price    Money
		quantity int64
		want     error
	}{
		{"基準価格ちょうど", ShopReady, "alice", 3, "bread", 40, 10, nil},
		{"支払い待ちでも使える", ShopPaying, "alice", 1, "bread", 1, 1, nil},
		{"基準価格を超える", ShopReady, "alice", 1, "bread", 41, 10, ErrPriceTooHigh},
		{"加工品でない", ShopReady, "alice", 1, "wheat", 1, 1, ErrUnknownGoods},
		{"4つ目の棚", ShopReady, "alice", 4, "bread", 40, 1, ErrInvalidDisplay},
		{"0番の棚", ShopReady, "alice", 0, "bread", 40, 1, ErrInvalidDisplay},
		{"0個", ShopReady, "alice", 1, "bread", 40, 0, ErrInvalidDisplay},
		{"無料", ShopReady, "alice", 1, "bread", 0, 1, ErrInvalidDisplay},
		{"売り上げが上限を超える", ShopReady, "alice", 1, "bread", 40, math.MaxInt64, ErrInvalidDisplay},
		{"設置中", ShopPending, "alice", 1, "bread", 40, 1, ErrShopNotReady},
		{"ほかのプレイヤー", ShopReady, "bob", 1, "bread", 40, 1, ErrNotOwner},
	} {
		t.Run(tt.name, func(t *testing.T) {
			d, err := Shop{ID: "s", Owner: "alice", Status: tt.status}.Place("d", tt.player, tt.shelf, tt.item, tt.price, tt.quantity)
			if !errors.Is(err, tt.want) || (err == nil && (d.Remaining != tt.quantity || d.Status != DisplayReserving)) {
				t.Fatalf("got %+v, %v; want %v", d, err, tt.want)
			}
		})
	}
}

func TestVisit(t *testing.T) {
	for _, tt := range []struct {
		name                   string
		remaining, today, sold int64
	}{
		{"1日分", 12, 11, 5},
		{"2日分をまとめて", 12, 12, 10},
		{"残りまで", 12, 13, 12},
		{"1日分に足りない残り", 4, 11, 4},
		{"長い停止", 12, math.MaxInt64, 12},
		{"多くの在庫と長い停止", math.MaxInt64 / 40, 1010, 5000},
	} {
		t.Run(tt.name, func(t *testing.T) {
			d := Display{ID: "d", Player: "alice", UnitPrice: 40, Quantity: tt.remaining, Remaining: tt.remaining, Status: DisplayOpen, VisitedDate: 10}
			sale, err := d.Visit("s", tt.today)
			want := Sale{ID: "s", Display: "d", Player: "alice", Quantity: tt.sold, Total: Money(40 * tt.sold), Date: tt.today, Status: SaleIssuing}
			if err != nil || sale != want || d.Remaining != tt.remaining-tt.sold || d.VisitedDate != tt.today {
				t.Fatalf("got %+v, %+v, %v", sale, d, err)
			}
			if _, err := d.Visit("s2", tt.today); !errors.Is(err, ErrDisplayNotOpen) {
				t.Fatalf("second visit on the same date: %v", err)
			}
		})
	}
}

func TestDisplayStatus(t *testing.T) {
	d := Display{Player: "alice", Quantity: 5, Remaining: 5, Status: DisplayReserving}
	if _, err := d.Withdraw("alice"); !errors.Is(err, ErrDisplayNotOpen) {
		t.Fatalf("withdraw before opening: %v", err)
	}
	if changed, err := d.Open(7); !changed || err != nil || d.VisitedDate != 7 {
		t.Fatalf("got %+v, %v, %v", d, changed, err)
	}
	if changed, err := d.Open(8); changed || err != nil || d.VisitedDate != 7 {
		t.Fatalf("reopened: %+v, %v, %v", d, changed, err)
	}
	if _, err := d.Reject("insufficient_stock"); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("reject after opening: %v", err)
	}
	if _, err := d.Withdraw("bob"); !errors.Is(err, ErrNotOwner) {
		t.Fatalf("withdraw by others: %v", err)
	}
	d.Remaining = 0
	if d.CloseIfSoldOut(true) || !d.CloseIfSoldOut(false) || d.Status != DisplaySoldOut {
		t.Fatalf("got %+v", d)
	}
}

func TestCalendar(t *testing.T) {
	epoch := time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)
	c := Calendar{Epoch: epoch, Rate: 24}
	for elapsed, want := range map[time.Duration]int64{-time.Hour: 0, 0: 0, time.Hour - time.Millisecond: 0, time.Hour: 1, 50 * time.Hour: 50} {
		if got := c.At(epoch.Add(elapsed)).Date(); got != want {
			t.Errorf("date after %v = %d, want %d", elapsed, got, want)
		}
	}
}

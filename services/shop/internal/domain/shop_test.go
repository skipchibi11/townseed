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

func TestSell(t *testing.T) {
	for _, tt := range []struct {
		name                    string
		remaining, wanted, sold int64
	}{
		{"欲しい数だけ", 12, 5, 5},
		{"残りまで", 4, 5, 4},
		{"多くの在庫と需要", math.MaxInt64 / 40, math.MaxInt64, math.MaxInt64 / 40},
	} {
		t.Run(tt.name, func(t *testing.T) {
			d := Display{ID: "d", Player: "alice", UnitPrice: 40, Quantity: tt.remaining, Remaining: tt.remaining, Status: DisplayOpen}
			sale, err := d.Sell("s", "p", tt.wanted, 10)
			want := Sale{ID: "s", Purchase: "p", Display: "d", Player: "alice", Quantity: tt.sold, Total: Money(40 * tt.sold), Tax: Money(4 * tt.sold), Date: 10, Status: SaleHolding}
			if err != nil || sale != want || d.Remaining != tt.remaining-tt.sold {
				t.Fatalf("got %+v, %+v, %v", sale, d, err)
			}
			if err := d.Restock(sale.Quantity + 1); !errors.Is(err, ErrInvalidTransition) {
				t.Fatalf("restock more than sold: %v", err)
			}
			if err := d.Restock(sale.Quantity); err != nil || d.Remaining != d.Quantity {
				t.Fatalf("restock: %+v, %v", d, err)
			}
		})
	}
	for name, d := range map[string]Display{"売り切れ": {Quantity: 5, Status: DisplayOpen}, "取り下げ中": {Quantity: 5, Remaining: 5, Status: DisplayWithdrawing}} {
		if _, err := d.Sell("s", "p", 1, 10); !errors.Is(err, ErrDisplayNotOpen) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestSalesTax(t *testing.T) {
	for total, want := range map[Money]Money{1: 0, 9: 0, 10: 1, 19: 1, 95: 9, 100: 10, 199: 19, 1234: 123, math.MaxInt64: math.MaxInt64 / 10} {
		if got := salesTax(total); got != want {
			t.Errorf("tax on %d = %d, want %d", total, got, want)
		}
	}
}

func TestSaleStatus(t *testing.T) {
	sale := Sale{Status: SaleHolding}
	if _, err := sale.Issued(); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("issued before the funds are held: %v", err)
	}
	for _, step := range []func() (bool, error){sale.FundsHeld, sale.Issued, sale.Paid} {
		if changed, err := step(); !changed || err != nil {
			t.Fatalf("got %+v, %v, %v", sale, changed, err)
		}
	}
	if changed, err := sale.FundsHeld(); changed || err != nil || sale.Status != SaleCompleted {
		t.Fatalf("held again: %+v, %v, %v", sale, changed, err)
	}
	if _, err := sale.Cancel(); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("cancelled after the payment: %v", err)
	}
}

func TestDisplayStatus(t *testing.T) {
	d := Display{Player: "alice", Quantity: 5, Remaining: 5, Status: DisplayReserving}
	if _, err := d.Withdraw("alice"); !errors.Is(err, ErrDisplayNotOpen) {
		t.Fatalf("withdraw before opening: %v", err)
	}
	if changed, err := d.Open(); !changed || err != nil {
		t.Fatalf("got %+v, %v, %v", d, changed, err)
	}
	if changed, err := d.Open(); changed || err != nil {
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

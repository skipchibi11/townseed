package domain

import (
	"errors"
	"slices"
	"testing"
)

func TestOffer(t *testing.T) {
	bought := Parcel{Terrain: Plain, Owner: "alice", Use: Farmland, Version: 3}
	starter, purchasing, unowned := bought, bought, bought
	starter.Starter, purchasing.InPurchase, unowned.Owner = true, true, ""
	for _, tt := range []struct {
		name   string
		parcel Parcel
		player PlayerID
		price  Money
		want   error
	}{
		{"購入した区画", bought, "alice", 1, nil},
		{"0シード", bought, "alice", 0, ErrInvalidPrice},
		{"ほかのプレイヤー", bought, "bob", 1, ErrNotOwner},
		{"初期区画", starter, "alice", 1, ErrNotSellable},
		{"手続き中", purchasing, "alice", 1, ErrParcelInPurchase},
		{"所有者がいない", unowned, "", 1, ErrNotOwner},
	} {
		before := tt.parcel
		if err := tt.parcel.Offer(tt.player, tt.price); !errors.Is(err, tt.want) || (err != nil && tt.parcel != before) {
			t.Errorf("%s: %+v, %v", tt.name, tt.parcel, err)
		}
	}
	if err := bought.Offer("alice", 700); err != nil {
		t.Fatal(err)
	}
	if _, ok := bought.PriceFor("alice"); ok {
		t.Error("the owner can buy the own parcel")
	}
	if price, ok := bought.PriceFor("bob"); !ok || price != 700 {
		t.Errorf("price = %d, %t", price, ok)
	}
	if err := bought.Withdraw("bob"); !errors.Is(err, ErrNotOwner) {
		t.Errorf("withdrawn by another player: %v", err)
	}
	if err := bought.Withdraw("alice"); err != nil || bought.AskingPrice != 0 {
		t.Errorf("withdrawal: %+v, %v", bought, err)
	}
	if _, ok := bought.PriceFor("bob"); ok {
		t.Error("withdrawn parcel is for sale")
	}
}

func TestResale(t *testing.T) {
	parcel := Parcel{ID: "a", Terrain: Plain, Owner: "alice", Use: Business, AskingPrice: 700, Version: 3}
	for _, tt := range []struct {
		buyer PlayerID
		price Money
		want  error
	}{{"alice", 700, ErrParcelOwned}, {"bob", 699, ErrPriceChanged}} {
		if _, err := parcel.StartResale("p", tt.buyer, tt.price); !errors.Is(err, tt.want) || parcel.InPurchase {
			t.Errorf("%+v: %v", tt, err)
		}
	}
	purchase, err := parcel.StartResale("p", "bob", 700)
	if err != nil || !parcel.InPurchase || parcel.Version != 4 || purchase.Version != 4 || purchase.Seller != "alice" ||
		purchase.Use != Business || purchase.Status != PurchasePreparing || !slices.Equal(purchase.Awaiting, []User{"production", "shop"}) {
		t.Fatalf("got %+v, %+v, %v", purchase, parcel, err)
	}
	if err := purchase.HandOver(&parcel); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("handed over before the checks: %v", err)
	}
	// 全員の答えがそろうまで進まない。2回目の答えと、関係のない相手の答えは数えない
	for _, tt := range []struct {
		user    User
		counted bool
		status  PurchaseStatus
	}{{"shop", true, PurchasePreparing}, {"shop", false, PurchasePreparing}, {"farm", false, PurchasePreparing}, {"production", true, PurchasePending}, {"production", false, PurchasePending}} {
		if counted := purchase.Checked(tt.user); counted != tt.counted || purchase.Status != tt.status {
			t.Fatalf("%s: %t, %s", tt.user, counted, purchase.Status)
		}
	}
	if err := purchase.HandOver(&parcel); err != nil || parcel != (Parcel{ID: "a", Terrain: Plain, Owner: "bob", Use: Business, Version: 5}) {
		t.Fatalf("got %+v, %v", parcel, err)
	}
	if err := purchase.Cancel(ReasonInUse); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("cancelled after the hand-over: %v", err)
	}
}

func TestBuyback(t *testing.T) {
	parcel := Parcel{ID: "a", Terrain: Plain, Owner: "alice", Use: Farmland, AskingPrice: 700, Version: 3}
	purchase, err := parcel.StartBuyback("p", "alice")
	if err != nil || purchase.Price != 250 || purchase.Buyer != "" || purchase.Requester() != "alice" || !slices.Equal(purchase.Awaiting, []User{"farm"}) {
		t.Fatalf("got %+v, %v", purchase, err)
	}
	purchase.Checked("farm")
	if err := purchase.HandOver(&parcel); err != nil || parcel != (Parcel{ID: "a", Terrain: Plain, Version: 5}) || parcel.CheckForSale() != nil {
		t.Fatalf("got %+v, %v", parcel, err)
	}
}

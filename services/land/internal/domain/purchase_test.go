package domain

import (
	"errors"
	"testing"
)

func TestStartPurchase(t *testing.T) {
	tests := []struct {
		name   string
		parcel Parcel
		want   error
	}{
		{"販売用の区画", Parcel{Terrain: Plain}, nil},
		{"川", Parcel{Terrain: Water}, ErrNotForSale},
		{"初期付与用の区画", Parcel{Terrain: Plain, Starter: true}, ErrNotForSale},
		{"所有者がいる", Parcel{Terrain: Plain, Owner: "bob"}, ErrParcelOwned},
		{"購入手続き中", Parcel{Terrain: Plain, InPurchase: true}, ErrParcelInPurchase},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			before := tt.parcel
			purchase, err := tt.parcel.StartPurchase("id", "alice", Business)
			if !errors.Is(err, tt.want) {
				t.Fatalf("got %v, want %v", err, tt.want)
			}
			if err != nil && tt.parcel != before {
				t.Fatal("failed purchase changed the parcel")
			}
			if err == nil && (!tt.parcel.InPurchase || tt.parcel.Owner != "" || purchase.Status != PurchasePending || purchase.Use != Business || purchase.Price != 500) {
				t.Fatalf("got %+v, %+v", tt.parcel, purchase)
			}
		})
	}
}

func TestStartPurchaseWithUnknownUse(t *testing.T) {
	for _, use := range []LandUse{"", "residential"} {
		parcel := Parcel{Terrain: Plain}
		if _, err := parcel.StartPurchase("id", "alice", use); !errors.Is(err, ErrUnknownLandUse) || parcel.InPurchase {
			t.Errorf("%q: %+v, %v", use, parcel, err)
		}
	}
}

func TestPurchaseTransitions(t *testing.T) {
	handOver := func(p *ParcelPurchase) error { return p.HandOver(&Parcel{}) }
	cancel := func(p *ParcelPurchase) error { return p.Cancel("insufficient_funds") }
	complete := (*ParcelPurchase).Complete
	for _, tt := range []struct {
		name   string
		change func(*ParcelPurchase) error
		from   PurchaseStatus
		to     PurchaseStatus
	}{
		{"引き渡し", handOver, PurchasePending, PurchasePaying},
		{"完了", complete, PurchasePaying, PurchaseCompleted},
		{"取り消し", cancel, PurchasePending, PurchaseCancelled},
	} {
		for _, status := range []PurchaseStatus{PurchasePending, PurchasePaying, PurchaseCompleted, PurchaseCancelled} {
			purchase := ParcelPurchase{Buyer: "alice", Status: status}
			err := tt.change(&purchase)
			if status == tt.from && (err != nil || purchase.Status != tt.to) {
				t.Errorf("%s from %s: %s, %v", tt.name, status, purchase.Status, err)
			}
			if status != tt.from && (!errors.Is(err, ErrInvalidTransition) || purchase.Status != status) {
				t.Errorf("%s from %s: %s, %v", tt.name, status, purchase.Status, err)
			}
		}
	}
}

func TestHandOver(t *testing.T) {
	purchase := ParcelPurchase{Parcel: "a", Buyer: "alice", Use: Business, Status: PurchasePending}
	if err := purchase.HandOver(&Parcel{ID: "b"}); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("handed over another parcel: %v", err)
	}
	if err := purchase.HandOver(&Parcel{ID: "a", Owner: "bob"}); !errors.Is(err, ErrParcelOwned) || purchase.Status != PurchasePending {
		t.Fatalf("handed over an owned parcel: %v", err)
	}
	parcel := Parcel{ID: "a", InPurchase: true, Version: 3}
	if err := purchase.HandOver(&parcel); err != nil || parcel != (Parcel{ID: "a", Owner: "alice", Use: Business, Version: 4}) {
		t.Fatalf("got %+v, %v", parcel, err)
	}
}

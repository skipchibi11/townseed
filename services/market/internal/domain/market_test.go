package domain

import (
	"errors"
	"math"
	"testing"
)

func listing(status ListingStatus, remaining int64) Listing {
	return Listing{ID: "l", Seller: "alice", Item: "wheat", UnitPrice: 30, Quantity: 10, Remaining: remaining, Status: status}
}

func TestNewListing(t *testing.T) {
	for _, tt := range []struct {
		name     string
		item     ItemID
		price    Money
		quantity int64
		err      error
	}{
		{"正しい出品", "wheat_seed", 1, 1, nil},
		{"合計が上限と同じ", "wheat", math.MaxInt64, 1, nil},
		{"合計が上限を超える", "wheat", math.MaxInt64/2 + 1, 2, ErrInvalidListing},
		{"価格が0", "wheat", 0, 1, ErrInvalidListing},
		{"数量が0", "wheat", 1, 0, ErrInvalidListing},
		{"負の数量", "wheat", 1, -1, ErrInvalidListing},
		{"品目の形が違う", "Wheat!", 1, 1, ErrInvalidListing},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := NewListing("l", "alice", tt.item, tt.price, tt.quantity); !errors.Is(err, tt.err) {
				t.Fatalf("got %v, want %v", err, tt.err)
			}
		})
	}
}

func TestPlaceOrder(t *testing.T) {
	for _, tt := range []struct {
		name     string
		listing  Listing
		buyer    PlayerID
		quantity int64
		err      error
	}{
		{"一部", listing(ListingOpen, 5), "bob", 2, nil},
		{"残りすべて", listing(ListingOpen, 5), "bob", 5, nil},
		{"残りを超える", listing(ListingOpen, 5), "bob", 6, ErrInsufficientRemaining},
		{"0個", listing(ListingOpen, 5), "bob", 0, ErrInvalidQuantity},
		{"負の数", listing(ListingOpen, 5), "bob", -1, ErrInvalidQuantity},
		{"自分の出品", listing(ListingOpen, 5), "alice", 1, ErrOwnListing},
		{"引当待ち", listing(ListingReserving, 5), "bob", 1, ErrListingNotOpen},
		{"取り下げ中", listing(ListingWithdrawing, 5), "bob", 1, ErrListingNotOpen},
	} {
		t.Run(tt.name, func(t *testing.T) {
			before := tt.listing
			order, err := tt.listing.PlaceOrder("o", tt.buyer, tt.quantity)
			if !errors.Is(err, tt.err) {
				t.Fatalf("got %v, want %v", err, tt.err)
			}
			if err != nil {
				if tt.listing != before {
					t.Fatal("failed order changed the listing")
				}
				return
			}
			if order.Total != Money(30*tt.quantity) || order.Status != OrderPending || tt.listing.Remaining != before.Remaining-tt.quantity {
				t.Fatalf("got %+v, %+v", order, tt.listing)
			}
			if err := tt.listing.Restore(order); err != nil || tt.listing != before {
				t.Fatalf("restored %+v, %v", tt.listing, err)
			}
		})
	}
	full := listing(ListingOpen, 10)
	if err := full.Restore(Order{Listing: "l", Quantity: 1}); !errors.Is(err, ErrInvalidQuantity) {
		t.Fatalf("restored more than sold: %v", err)
	}
}

func TestListingTransitions(t *testing.T) {
	all := []ListingStatus{ListingReserving, ListingOpen, ListingWithdrawing, ListingWithdrawn, ListingSoldOut, ListingRejected}
	for name, tt := range map[string]struct {
		change  func(*Listing) (bool, error)
		from    ListingStatus
		to      ListingStatus
		ignored []ListingStatus
	}{
		"販売開始":   {(*Listing).Open, ListingReserving, ListingOpen, []ListingStatus{ListingOpen, ListingWithdrawing, ListingWithdrawn, ListingSoldOut}},
		"引当失敗":   {func(l *Listing) (bool, error) { return l.Reject("x") }, ListingReserving, ListingRejected, []ListingStatus{ListingRejected}},
		"取り下げ":   {func(l *Listing) (bool, error) { return l.Withdraw("alice") }, ListingOpen, ListingWithdrawing, []ListingStatus{ListingWithdrawing, ListingWithdrawn}},
		"取り下げ完了": {(*Listing).FinishWithdrawal, ListingWithdrawing, ListingWithdrawn, []ListingStatus{ListingWithdrawn}},
	} {
		for _, status := range all {
			l := listing(status, 5)
			changed, err := tt.change(&l)
			want, wantChanged, wantErr := status, false, true
			if status == tt.from {
				want, wantChanged, wantErr = tt.to, true, false
			}
			for _, ignored := range tt.ignored {
				if status == ignored {
					wantErr = false
				}
			}
			if l.Status != want || changed != wantChanged || (err != nil) != wantErr {
				t.Errorf("%s from %s: %s, %v, %v", name, status, l.Status, changed, err)
			}
		}
	}
	l := listing(ListingOpen, 5)
	if _, err := l.Withdraw("bob"); !errors.Is(err, ErrNotSeller) {
		t.Fatalf("got %v", err)
	}
}

func TestCloseListing(t *testing.T) {
	for _, tt := range []struct {
		status    ListingStatus
		remaining int64
		active    int
		want      ListingStatus
		release   bool
	}{
		{ListingOpen, 0, 0, ListingSoldOut, false},
		{ListingOpen, 0, 1, ListingOpen, false},
		{ListingOpen, 1, 0, ListingOpen, false},
		{ListingWithdrawing, 0, 0, ListingWithdrawing, true},
		{ListingWithdrawing, 3, 1, ListingWithdrawing, false},
	} {
		l := listing(tt.status, tt.remaining)
		l.CloseIfSoldOut(tt.active)
		if l.Status != tt.want || l.ReadyToRelease(tt.active) != tt.release {
			t.Errorf("%+v: got %s, %v", tt, l.Status, l.ReadyToRelease(tt.active))
		}
	}
}

func TestOrderTransitions(t *testing.T) {
	const (
		P, F, G, X, D, C = OrderPending, OrderFundsHeld, OrderGoodsTransferred, OrderCompensating, OrderCompleted, OrderCancelled
	)
	for name, tt := range map[string]struct {
		change   func(*Order) (bool, error)
		from, to OrderStatus
		ignored  []OrderStatus
	}{
		"代金を確保":     {(*Order).FundsHeld, P, F, []OrderStatus{F, G, X, D, C}},
		"代金を確保できない": {func(o *Order) (bool, error) { return o.FundsRejected("x") }, P, C, []OrderStatus{C}},
		"商品を移転":     {(*Order).GoodsTransferred, F, G, []OrderStatus{G, D}},
		"商品を移転できない": {(*Order).GoodsRejected, F, X, []OrderStatus{X, C}},
		"確保を解除":     {(*Order).FundsReleased, X, C, []OrderStatus{C}},
		"支払い":       {(*Order).Paid, G, D, []OrderStatus{D}},
	} {
		for _, status := range []OrderStatus{P, F, G, X, D, C} {
			o := Order{Status: status}
			changed, err := tt.change(&o)
			want, wantErr := status, true
			if status == tt.from {
				want, wantErr = tt.to, false
			}
			for _, ignored := range tt.ignored {
				if status == ignored {
					wantErr = false
				}
			}
			if o.Status != want || changed != (status == tt.from) || (err != nil) != wantErr {
				t.Errorf("%s from %s: %s, %v, %v", name, status, o.Status, changed, err)
			}
			if changed && (o.Status == C) != (o.CancelReason != "") {
				t.Errorf("%s: reason = %q", name, o.CancelReason)
			}
		}
	}
}

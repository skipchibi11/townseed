package domain

import (
	"errors"
	"math"
	"testing"
)

func placed(remaining int64) Reservation {
	return Reservation{ReservationTerms: ReservationTerms{"r", "alice", "wheat", 5}, Remaining: remaining, Status: ReservationPlaced}
}

func TestReserve(t *testing.T) {
	for _, tt := range []struct {
		name     string
		quantity int64
		want     int64
		err      error
	}{
		{"使える数をすべて引当", 7, 10, nil},
		{"引当済みの数は使えない", 8, 3, ErrInsufficientStock},
		{"0個", 0, 3, ErrInvalidQuantity},
		{"負の数", -1, 3, ErrInvalidQuantity},
	} {
		t.Run(tt.name, func(t *testing.T) {
			stock := Stock{OnHand: 10, Reserved: 3}
			if err := stock.Reserve(tt.quantity); !errors.Is(err, tt.err) || stock.Reserved != tt.want || stock.OnHand != 10 {
				t.Fatalf("got %+v, %v", stock, err)
			}
		})
	}
	stock := Stock{OnHand: 10, Reserved: 3}
	if err := stock.Issue(8); !errors.Is(err, ErrInsufficientStock) {
		t.Fatalf("issued reserved stock: %v", err)
	}
}

func TestNewReservation(t *testing.T) {
	for _, terms := range []ReservationTerms{
		{"", "alice", "wheat", 1}, {"r", "", "wheat", 1}, {"r", "alice", "", 1}, {"r", "alice", "wheat", 0},
	} {
		if _, err := NewReservation(terms); !errors.Is(err, ErrInvalidReservation) {
			t.Errorf("%+v: %v", terms, err)
		}
	}
}

func TestTransfer(t *testing.T) {
	released := placed(0)
	released.Status = ReservationReleased
	for _, tt := range []struct {
		name        string
		reservation Reservation
		to          Stock
		quantity    int64
		err         error
	}{
		{"一部", placed(5), Stock{Owner: "bob", Item: "wheat"}, 2, nil},
		{"残りすべて", placed(5), Stock{Owner: "bob", Item: "wheat", OnHand: 1}, 5, nil},
		{"残りを超える", placed(4), Stock{Owner: "bob", Item: "wheat"}, 5, ErrInsufficientReservation},
		{"解除済み", released, Stock{Owner: "bob", Item: "wheat"}, 1, ErrInsufficientReservation},
		{"自分へ", placed(5), Stock{Owner: "alice", Item: "wheat"}, 1, ErrInvalidTransfer},
		{"負の数", placed(5), Stock{Owner: "bob", Item: "wheat"}, -1, ErrInvalidTransfer},
		{"別の品目", placed(5), Stock{Owner: "bob", Item: "carrot"}, 1, ErrInvalidTransfer},
		{"受け取る側の上限を超える", placed(5), Stock{Owner: "bob", Item: "wheat", OnHand: math.MaxInt64}, 1, ErrInvalidQuantity},
	} {
		t.Run(tt.name, func(t *testing.T) {
			from := Stock{Owner: "alice", Item: "wheat", OnHand: 10, Reserved: 5}
			wantReservation, wantFrom, wantTo := tt.reservation, from, tt.to
			if tt.err == nil {
				wantReservation.Remaining -= tt.quantity
				wantFrom.OnHand -= tt.quantity
				wantFrom.Reserved -= tt.quantity
				wantTo.OnHand += tt.quantity
			}
			err := tt.reservation.Transfer(&from, &tt.to, tt.quantity)
			if !errors.Is(err, tt.err) || tt.reservation != wantReservation || from != wantFrom || tt.to != wantTo {
				t.Fatalf("got %+v, %+v, %+v, %v", tt.reservation, from, tt.to, err)
			}
		})
	}
}

func TestRelease(t *testing.T) {
	stock := Stock{Owner: "alice", Item: "wheat", OnHand: 10, Reserved: 7}
	reservation := placed(3)
	if changed, err := reservation.Release(&stock); !changed || err != nil || stock.Reserved != 4 || reservation.Remaining != 0 {
		t.Fatalf("got %v, %v, %+v", changed, err, stock)
	}
	if changed, err := reservation.Release(&stock); changed || err != nil || stock.Reserved != 4 {
		t.Fatalf("released twice: %v, %v, %+v", changed, err, stock)
	}
	rejected := placed(3)
	rejected.Reject(RejectInsufficientStock)
	if _, err := rejected.Release(&stock); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("got %v", err)
	}
}

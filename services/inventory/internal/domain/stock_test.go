package domain

import (
	"errors"
	"math"
	"testing"
)

func TestStock(t *testing.T) {
	receive := func(q int64) func(*Stock) error { return func(s *Stock) error { return s.Receive(q) } }
	issue := func(q int64) func(*Stock) error { return func(s *Stock) error { return s.Issue(q) } }
	tests := []struct {
		name   string
		start  int64
		change func(*Stock) error
		want   int64
		err    error
	}{
		{"入庫", 1, receive(2), 3, nil},
		{"0個の入庫", 1, receive(0), 1, ErrInvalidQuantity},
		{"上限を超える入庫", math.MaxInt64, receive(1), math.MaxInt64, ErrInvalidQuantity},
		{"すべて出庫", 2, issue(2), 0, nil},
		{"足りない出庫", 1, issue(2), 1, ErrInsufficientStock},
		{"負の出庫", 1, issue(-1), 1, ErrInvalidQuantity},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stock := Stock{OnHand: tt.start}
			if err := tt.change(&stock); !errors.Is(err, tt.err) || stock.OnHand != tt.want {
				t.Fatalf("got %d, %v; want %d, %v", stock.OnHand, err, tt.want, tt.err)
			}
		})
	}
}

func TestItemsOfCrop(t *testing.T) {
	if produce, seed, err := ItemsOfCrop("wheat"); produce != "wheat" || seed != "wheat_seed" || err != nil {
		t.Fatalf("got %q, %q, %v", produce, seed, err)
	}
	if _, _, err := ItemsOfCrop("gold"); !errors.Is(err, ErrUnknownItem) {
		t.Fatalf("got %v", err)
	}
}

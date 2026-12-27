package domain

import (
	"errors"
	"slices"
	"testing"
)

func TestNewIssue(t *testing.T) {
	issue, err := NewIssue("i", "alice", []IssueLine{{"potato", 3}, {"carrot", 2}})
	if err != nil || !slices.Equal(issue.Lines, []IssueLine{{"carrot", 2}, {"potato", 3}}) {
		t.Fatalf("got %+v, %v", issue, err)
	}
	for _, tt := range []struct {
		id    IssueID
		owner PlayerID
		lines []IssueLine
	}{
		{"", "alice", []IssueLine{{"wheat", 1}}},
		{"i", "", []IssueLine{{"wheat", 1}}},
		{"i", "alice", nil},
		{"i", "alice", []IssueLine{{"", 1}}},
		{"i", "alice", []IssueLine{{"wheat", 0}}},
		{"i", "alice", []IssueLine{{"wheat", 1}, {"carrot", 1}, {"wheat", 1}}},
	} {
		if _, err := NewIssue(tt.id, tt.owner, tt.lines); !errors.Is(err, ErrInvalidIssue) {
			t.Errorf("%+v: %v", tt, err)
		}
	}
}

func TestTakeFrom(t *testing.T) {
	issue, err := NewIssue("i", "alice", []IssueLine{{"carrot", 3}, {"potato", 3}})
	if err != nil {
		t.Fatal(err)
	}
	carrot := Stock{Owner: "alice", Item: "carrot", OnHand: 5}
	for _, tt := range []struct {
		name   string
		potato Stock
		err    error
	}{
		{"そろっている", Stock{Owner: "alice", Item: "potato", OnHand: 4, Reserved: 1}, nil},
		{"引当済みの分は使えない", Stock{Owner: "alice", Item: "potato", OnHand: 5, Reserved: 3}, ErrInsufficientStock},
		{"ほかのプレイヤーの在庫", Stock{Owner: "bob", Item: "potato", OnHand: 9}, ErrInvalidIssue},
		{"別の品目", Stock{Owner: "alice", Item: "wheat", OnHand: 9}, ErrInvalidIssue},
	} {
		t.Run(tt.name, func(t *testing.T) {
			stocks := []Stock{carrot, tt.potato}
			want := slices.Clone(stocks)
			if tt.err == nil {
				want[0].OnHand -= 3
				want[1].OnHand -= 3
			}
			if err := issue.TakeFrom(stocks); !errors.Is(err, tt.err) || !slices.Equal(stocks, want) {
				t.Fatalf("got %+v, %v; want %+v", stocks, err, want)
			}
		})
	}
}

func TestNewReceipt(t *testing.T) {
	for _, tt := range []struct {
		name     string
		id       ReceiptID
		owner    PlayerID
		item     ItemID
		quantity int64
		err      error
	}{
		{"加工品", "r", "alice", "flour", 3, nil},
		{"IDがない", "", "alice", "flour", 3, ErrInvalidReceipt},
		{"持ち主がいない", "r", "", "flour", 3, ErrInvalidReceipt},
		{"0個", "r", "alice", "flour", 0, ErrInvalidReceipt},
		{"知らない品目", "r", "alice", "gold", 3, ErrUnknownItem},
	} {
		if _, err := NewReceipt(tt.id, tt.owner, tt.item, tt.quantity); !errors.Is(err, tt.err) {
			t.Errorf("%s: %v", tt.name, err)
		}
	}
}

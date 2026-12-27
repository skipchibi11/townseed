package domain

import (
	"errors"
	"math"
	"testing"
)

func TestAccountHold(t *testing.T) {
	hold := func(m Money) func(*Account) error { return func(a *Account) error { return a.Hold(m) } }
	release := func(m Money) func(*Account) error { return func(a *Account) error { return a.Release(m) } }
	tests := []struct {
		name   string
		change func(*Account) error
		want   Money
		err    error
	}{
		{"使える金額をすべて確保", hold(70), 100, nil},
		{"確保中の金額は使えない", hold(71), 30, ErrInsufficientFunds},
		{"0の確保", hold(0), 30, ErrInvalidAmount},
		{"負の確保", hold(-1), 30, ErrInvalidAmount},
		{"上限の確保", hold(math.MaxInt64), 30, ErrInsufficientFunds},
		{"解除", release(30), 0, nil},
		{"確保を超える解除", release(31), 30, ErrInvalidAmount},
		{"負の解除", release(-1), 30, ErrInvalidAmount},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			account := Account{Owner: PlayerOwner("alice"), Balance: 100, Held: 30}
			if err := tt.change(&account); !errors.Is(err, tt.err) || account.Held != tt.want || account.Balance != 100 {
				t.Fatalf("got %+v, %v; want held %d, %v", account, err, tt.want, tt.err)
			}
		})
	}
}

func TestIssue(t *testing.T) {
	operator, alice := Account{Owner: Operator}, Account{Owner: PlayerOwner("alice")}
	if err := Issue(&operator, &alice, StarterFunds); err != nil || operator.Balance != -1000 || alice.Balance != 1000 {
		t.Fatalf("got %+v, %+v, %v", operator, alice, err)
	}
	if err := Issue(&alice, &operator, 1); !errors.Is(err, ErrInvalidTransfer) {
		t.Fatalf("player issued money: %v", err)
	}
}

func TestSettle(t *testing.T) {
	tests := []struct {
		name         string
		payeeBalance Money
		payee        Owner
		amount       Money
		err          error
	}{
		{"プレイヤーへの支払い", 5, PlayerOwner("bob"), 30, nil},
		{"運営への支払い", -1000, Operator, 30, nil},
		{"確保を超える支払い", 5, PlayerOwner("bob"), 31, ErrInvalidAmount},
		{"自分への支払い", 5, PlayerOwner("alice"), 30, ErrInvalidTransfer},
		{"受け取る側の上限を超える支払い", math.MaxInt64, PlayerOwner("bob"), 30, ErrInvalidAmount},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			payer := Account{Owner: PlayerOwner("alice"), Balance: 100, Held: 30}
			payee := Account{Owner: tt.payee, Balance: tt.payeeBalance}
			wantPayer, wantPayee := payer, payee
			if tt.err == nil {
				wantPayer.Balance, wantPayer.Held = 70, 0
				wantPayee.Balance += tt.amount
			}
			if err := Settle(&payer, &payee, tt.amount); !errors.Is(err, tt.err) || payer != wantPayer || payee != wantPayee {
				t.Fatalf("got %+v, %+v, %v", payer, payee, err)
			}
		})
	}
}

func TestNewHold(t *testing.T) {
	valid := HoldTerms{"id", "alice", PlayerOwner("bob"), 1, "goods_purchase"}
	if hold, err := NewHold(valid); err != nil || hold.Status != HoldPlaced {
		t.Fatalf("got %+v, %v", hold, err)
	}
	for name, change := range map[string]func(*HoldTerms){
		"IDがない":     func(h *HoldTerms) { h.ID = "" },
		"支払う側がない":   func(h *HoldTerms) { h.Payer = "" },
		"自分への支払い":   func(h *HoldTerms) { h.Payee = PlayerOwner("alice") },
		"支払先がない":    func(h *HoldTerms) { h.Payee = Owner{} },
		"支払先のIDがない": func(h *HoldTerms) { h.Payee = PlayerOwner("") },
		"運営にIDがある":  func(h *HoldTerms) { h.Payee.Kind = OwnerOperator },
		"金額が0":      func(h *HoldTerms) { h.Amount = 0 },
		"用途がない":     func(h *HoldTerms) { h.Purpose = "" },
	} {
		t.Run(name, func(t *testing.T) {
			terms := valid
			change(&terms)
			if _, err := NewHold(terms); !errors.Is(err, ErrInvalidHold) {
				t.Fatalf("got %v", err)
			}
		})
	}
}

func TestHoldFinish(t *testing.T) {
	tests := []struct {
		from, to HoldStatus
		changed  bool
		err      error
	}{
		{HoldPlaced, HoldSettled, true, nil},
		{HoldPlaced, HoldReleased, true, nil},
		{HoldSettled, HoldSettled, false, nil},
		{HoldReleased, HoldReleased, false, nil},
		{HoldSettled, HoldReleased, false, ErrInvalidTransition},
		{HoldReleased, HoldSettled, false, ErrInvalidTransition},
		{HoldRejected, HoldSettled, false, ErrInvalidTransition},
		{HoldRejected, HoldReleased, false, ErrInvalidTransition},
		{HoldPlaced, HoldRejected, false, ErrInvalidTransition},
	}
	for _, tt := range tests {
		t.Run(string(tt.from+"から"+tt.to), func(t *testing.T) {
			hold := Hold{Status: tt.from}
			want := tt.from
			if tt.changed {
				want = tt.to
			}
			if changed, err := hold.Finish(tt.to); changed != tt.changed || !errors.Is(err, tt.err) || hold.Status != want {
				t.Fatalf("got %v, %v, %s", changed, err, hold.Status)
			}
		})
	}
}

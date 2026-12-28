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

func TestCollect(t *testing.T) {
	for _, tt := range []struct {
		name     string
		from, to Owner
		amount   Money
		err      error
	}{
		{"使える金額をすべて回収", PlayerOwner("alice"), Operator, 70, nil},
		{"確保中の金額は回収できない", PlayerOwner("alice"), Operator, 71, ErrInsufficientFunds},
		{"0の回収", PlayerOwner("alice"), Operator, 0, ErrInvalidAmount},
		{"負の回収", PlayerOwner("alice"), Operator, -1, ErrInvalidAmount},
		{"運営以外への回収", PlayerOwner("alice"), PlayerOwner("bob"), 1, ErrInvalidTransfer},
		{"運営からの回収", Operator, Operator, 1, ErrInvalidTransfer},
	} {
		from, to := Account{Owner: tt.from, Balance: 100, Held: 30}, Account{Owner: tt.to, Balance: -5}
		wantFrom, wantTo := from, to
		if tt.err == nil {
			wantFrom.Balance -= tt.amount
			wantTo.Balance += tt.amount
		}
		if err := Collect(&from, &to, tt.amount); !errors.Is(err, tt.err) || from != wantFrom || to != wantTo {
			t.Errorf("%s: got %+v, %+v, %v", tt.name, from, to, err)
		}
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
	valid := HoldTerms{"id", PlayerOwner("alice"), PlayerOwner("bob"), 10, 9, "goods_purchase"}
	residents := valid
	residents.Payer = Residents
	if _, err := NewHold(residents); err != nil {
		t.Fatal(err)
	}
	if hold, err := NewHold(valid); err != nil || hold.Status != HoldPlaced {
		t.Fatalf("got %+v, %v", hold, err)
	}
	for name, change := range map[string]func(*HoldTerms){
		"IDがない":     func(h *HoldTerms) { h.ID = "" },
		"支払う側がない":   func(h *HoldTerms) { h.Payer = Owner{} },
		"自分への支払い":   func(h *HoldTerms) { h.Payee = PlayerOwner("alice") },
		"支払先がない":    func(h *HoldTerms) { h.Payee = Owner{} },
		"支払先のIDがない": func(h *HoldTerms) { h.Payee = PlayerOwner("") },
		"運営にIDがある":  func(h *HoldTerms) { h.Payee.Kind = OwnerOperator },
		"運営の支払い":    func(h *HoldTerms) { h.Payer = Operator },
		"住民にIDがある":  func(h *HoldTerms) { h.Payer.Kind = OwnerResidents },
		"住民への支払い":   func(h *HoldTerms) { h.Payee = Residents },
		"金額が0":      func(h *HoldTerms) { h.Amount = 0 },
		"税が負":       func(h *HoldTerms) { h.Tax = -1 },
		"税が全額":      func(h *HoldTerms) { h.Tax = 10 },
		"運営への支払いの税": func(h *HoldTerms) { h.Payee = Operator },
		"税と同じ用途":    func(h *HoldTerms) { h.Purpose = SalesTaxReason },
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

func TestAllowance(t *testing.T) {
	for _, tt := range []struct {
		name                         string
		amount, limit, balance, want Money
	}{
		{"全額", 600, 4200, 0, 600},
		{"上限ちょうどまで", 600, 4200, 3600, 600},
		{"上限までの残り", 600, 4200, 3601, 599},
		{"上限に達している", 600, 4200, 4200, 0},
		{"人口が減り、上限を超えている", 600, 4200, 5000, 0},
		{"大きな金額", math.MaxInt64, math.MaxInt64, 1, math.MaxInt64 - 1},
	} {
		allowance, err := NewAllowance("id", tt.amount, tt.limit)
		if got := allowance.Issuable(Account{Owner: Residents, Balance: tt.balance}); err != nil || got != tt.want {
			t.Errorf("%s: got %d, %v; want %d", tt.name, got, err, tt.want)
		}
	}
	for _, invalid := range []Allowance{{"", 1, 1}, {"id", 0, 1}, {"id", -1, 1}, {"id", 1, 0}} {
		if _, err := NewAllowance(invalid.ID, invalid.Amount, invalid.Limit); !errors.Is(err, ErrInvalidAllowance) {
			t.Errorf("%+v is accepted", invalid)
		}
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

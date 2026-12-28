// Package domain は口座と代金の確保の規則を表す。
package domain

import (
	"errors"
	"math"
)

var (
	ErrInsufficientFunds = errors.New("funds are insufficient")
	ErrInvalidAmount     = errors.New("amount is invalid")
	ErrInvalidTransfer   = errors.New("transfer is invalid")
)

type (
	PlayerID string
	// Money は通貨の最小単位で表した金額。
	Money int64
)

// StarterFunds は、登録時に1回だけ発行する初期資金の標準の額。
const StarterFunds Money = 1000

type OwnerKind string

const (
	OwnerOperator  OwnerKind = "operator"
	OwnerPlayer    OwnerKind = "player"
	OwnerResidents OwnerKind = "residents"
)

// Owner は口座の持ち主。プレイヤーでなければPlayerIDは空になる。
type Owner struct {
	Kind     OwnerKind
	PlayerID PlayerID
}

var (
	// Operator は運営の口座の持ち主。
	Operator = Owner{Kind: OwnerOperator}
	// Residents は住民の口座の持ち主。街全体で1つの口座を使う。
	Residents = Owner{Kind: OwnerResidents}
)

func PlayerOwner(id PlayerID) Owner { return Owner{OwnerPlayer, id} }

func (o Owner) isPlayer() bool { return o.Kind == OwnerPlayer && o.PlayerID != "" }

// Account は通貨の口座。Heldは残高のうち確保中の金額。
type Account struct {
	ID      int64
	Owner   Owner
	Balance Money
	Held    Money
}

// Available は、確保中の金額を除いた使える金額を返す。
func (a Account) Available() Money { return a.Balance - a.Held }

// Hold は支払い予定の金額を確保する。足りなければ何も変えない。
func (a *Account) Hold(amount Money) error {
	if amount < 1 {
		return ErrInvalidAmount
	}
	if a.Available() < amount {
		return ErrInsufficientFunds
	}
	a.Held += amount
	return nil
}

// Release は確保をやめ、再び使えるようにする。
func (a *Account) Release(amount Money) error {
	if amount < 1 || a.Held < amount {
		return ErrInvalidAmount
	}
	a.Held -= amount
	return nil
}

// Issue は、運営の口座から通貨を発行する。運営の残高は負になってよい。
func Issue(operator, to *Account, amount Money) error {
	if operator.Owner != Operator || to.Owner == Operator {
		return ErrInvalidTransfer
	}
	return transfer(operator, to, amount)
}

// Collect は、運営の口座へ通貨を回収する。
func Collect(from, operator *Account, amount Money) error {
	if operator.Owner != Operator || from.Owner == Operator {
		return ErrInvalidTransfer
	}
	if from.Available() < amount {
		return ErrInsufficientFunds
	}
	return transfer(from, operator, amount)
}

// Settle は、確保した金額を支払先へ移す。
func Settle(payer, payee *Account, amount Money) error {
	if payer.Owner == payee.Owner {
		return ErrInvalidTransfer
	}
	if amount < 1 || payer.Held < amount {
		return ErrInvalidAmount
	}
	if err := transfer(payer, payee, amount); err != nil {
		return err
	}
	payer.Held -= amount
	return nil
}

func transfer(from, to *Account, amount Money) error {
	if amount < 1 || from.Balance < math.MinInt64+amount || to.Balance > math.MaxInt64-amount {
		return ErrInvalidAmount
	}
	from.Balance -= amount
	to.Balance += amount
	return nil
}

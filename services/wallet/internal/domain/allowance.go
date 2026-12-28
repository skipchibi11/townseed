package domain

import "errors"

var ErrInvalidAllowance = errors.New("allowance is invalid")

type AllowanceID string

// Allowance は、運営が住民の口座へ通貨を発行すること。Limitは、発行後の残高の上限。
// 同じIDの依頼が再送されたものかを、値の比較で判定する。
type Allowance struct {
	ID     AllowanceID
	Amount Money
	Limit  Money
}

// NewAllowance は、条件を確かめて発行を作る。
func NewAllowance(id AllowanceID, amount, limit Money) (Allowance, error) {
	if id == "" || amount < 1 || limit < 1 {
		return Allowance{}, ErrInvalidAllowance
	}
	return Allowance{id, amount, limit}, nil
}

// Issuable は、上限を超えずに発行できる金額を返す。人口が減り、残高がすでに上限を超えていれば0になる。
func (a Allowance) Issuable(residents Account) Money {
	return max(0, min(a.Amount, a.Limit-residents.Balance))
}

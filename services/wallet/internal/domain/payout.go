package domain

import "errors"

var ErrInvalidPayout = errors.New("payout is invalid")

type PayoutID string

// Payout は、運営が通貨を発行してプレイヤーへ支払うこと。
// 同じIDの依頼が再送されたものかを、値の比較で判定する。
type Payout struct {
	ID      PayoutID
	Payee   PlayerID
	Amount  Money
	Purpose string
}

// NewPayout は、条件を確かめて支払いを作る。
func NewPayout(id PayoutID, payee PlayerID, amount Money, purpose string) (Payout, error) {
	if id == "" || payee == "" || amount < 1 || !purposePattern.MatchString(purpose) {
		return Payout{}, ErrInvalidPayout
	}
	return Payout{id, payee, amount, purpose}, nil
}

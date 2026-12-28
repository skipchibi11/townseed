package domain

import (
	"errors"
	"regexp"
)

var (
	ErrInvalidHold       = errors.New("hold is invalid")
	ErrInvalidTransition = errors.New("hold cannot change to the requested status")
)

type HoldID string

type HoldStatus string

const (
	HoldPlaced   HoldStatus = "placed"
	HoldRejected HoldStatus = "rejected"
	HoldSettled  HoldStatus = "settled"
	HoldReleased HoldStatus = "released"
)

type RejectReason string

const (
	RejectInsufficientFunds RejectReason = "insufficient_funds"
	RejectAccountNotFound   RejectReason = "account_not_found"
)

// HoldTerms は確保の条件。同じIDの依頼が再送されたものかを、値の比較で判定する。
type HoldTerms struct {
	ID      HoldID
	Payer   Owner
	Payee   Owner
	Amount  Money
	Purpose string
}

// Hold は代金の確保と、その進行状態。
type Hold struct {
	HoldTerms
	Status       HoldStatus
	RejectReason RejectReason
}

var purposePattern = regexp.MustCompile(`^[a-z][a-z_]{0,63}$`)

// NewHold は、条件を確かめて確保を作る。支払えるのはプレイヤーと住民、受け取れるのはプレイヤーと運営だけ。
func NewHold(terms HoldTerms) (Hold, error) {
	switch {
	case terms.ID == "", terms.Amount < 1, terms.Payer == terms.Payee,
		!terms.Payer.isPlayer() && terms.Payer != Residents, !terms.Payee.isPlayer() && terms.Payee != Operator,
		!purposePattern.MatchString(terms.Purpose):
		return Hold{}, ErrInvalidHold
	}
	return Hold{HoldTerms: terms, Status: HoldPlaced}, nil
}

// Reject は、確保できなかったことを記録する。
func (h *Hold) Reject(reason RejectReason) {
	h.Status, h.RejectReason = HoldRejected, reason
}

// Finish は、確保中のものを支払い済みか解除済みにする。すでにその状態ならfalseを返す。
func (h *Hold) Finish(status HoldStatus) (bool, error) {
	if status != HoldSettled && status != HoldReleased {
		return false, ErrInvalidTransition
	}
	if h.Status == status {
		return false, nil
	}
	if h.Status != HoldPlaced {
		return false, ErrInvalidTransition
	}
	h.Status = status
	return true, nil
}

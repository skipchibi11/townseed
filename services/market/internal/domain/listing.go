// Package domain は出品と注文の規則を表す。
package domain

import (
	"errors"
	"math"
	"regexp"
)

var (
	ErrInvalidListing        = errors.New("listing is invalid")
	ErrListingNotFound       = errors.New("listing is not found")
	ErrListingNotOpen        = errors.New("listing is not open")
	ErrNotSeller             = errors.New("player is not the seller")
	ErrOwnListing            = errors.New("seller cannot buy their own listing")
	ErrInvalidQuantity       = errors.New("quantity is invalid")
	ErrInsufficientRemaining = errors.New("remaining quantity is insufficient")
	ErrInvalidTransition     = errors.New("status cannot change as requested")
)

type (
	PlayerID  string
	ItemID    string
	ListingID string
	OrderID   string
	// Money は通貨の最小単位で表した金額。
	Money int64
)

type ListingStatus string

const (
	ListingReserving   ListingStatus = "reserving"   // 在庫の引当待ち
	ListingOpen        ListingStatus = "open"        // 販売中
	ListingWithdrawing ListingStatus = "withdrawing" // 進行中の注文と、引当の解除待ち
	ListingWithdrawn   ListingStatus = "withdrawn"   // 取り下げ済み
	ListingSoldOut     ListingStatus = "sold_out"    // 完売
	ListingRejected    ListingStatus = "rejected"    // 在庫を引き当てられなかった
)

// Listing は、販売価格を付けて売りに出した商品。Remainingは、まだ注文されていない数。
type Listing struct {
	ID           ListingID
	Seller       PlayerID
	Item         ItemID
	UnitPrice    Money
	Quantity     int64
	Remaining    int64
	Status       ListingStatus
	RejectReason string
}

var itemPattern = regexp.MustCompile(`^[a-z][a-z_]{0,63}$`)

// NewListing は出品を作る。すべて売れたときの代金が、扱える金額に収まることも確かめる。
func NewListing(id ListingID, seller PlayerID, item ItemID, unitPrice Money, quantity int64) (Listing, error) {
	if !itemPattern.MatchString(string(item)) || unitPrice < 1 || quantity < 1 || int64(unitPrice) > math.MaxInt64/quantity {
		return Listing{}, ErrInvalidListing
	}
	return Listing{ID: id, Seller: seller, Item: item, UnitPrice: unitPrice, Quantity: quantity, Remaining: quantity, Status: ListingReserving}, nil
}

// Open は、在庫を引き当てられた出品の販売を始める。すでに始めていればfalseを返す。
func (l *Listing) Open() (bool, error) {
	switch l.Status {
	case ListingReserving:
		l.Status = ListingOpen
		return true, nil
	case ListingRejected:
		return false, ErrInvalidTransition
	}
	return false, nil
}

// Reject は、在庫を引き当てられなかった出品を終える。すでに終えていればfalseを返す。
func (l *Listing) Reject(reason string) (bool, error) {
	if l.Status == ListingRejected {
		return false, nil
	}
	if l.Status != ListingReserving || reason == "" {
		return false, ErrInvalidTransition
	}
	l.Status, l.RejectReason = ListingRejected, reason
	return true, nil
}

// PlaceOrder は注文を受け付け、その数を残りから除く。
func (l *Listing) PlaceOrder(id OrderID, buyer PlayerID, quantity int64) (Order, error) {
	switch {
	case quantity < 1:
		return Order{}, ErrInvalidQuantity
	case l.Status != ListingOpen:
		return Order{}, ErrListingNotOpen
	case buyer == l.Seller:
		return Order{}, ErrOwnListing
	case l.Remaining < quantity:
		return Order{}, ErrInsufficientRemaining
	}
	l.Remaining -= quantity
	return Order{
		ID: id, Listing: l.ID, Seller: l.Seller, Item: l.Item, Buyer: buyer,
		Quantity: quantity, Total: l.UnitPrice * Money(quantity), Status: OrderPending,
	}, nil
}

// Withdraw は新しい注文を止める。すでに取り下げていればfalseを返す。
func (l *Listing) Withdraw(player PlayerID) (bool, error) {
	if player != l.Seller {
		return false, ErrNotSeller
	}
	switch l.Status {
	case ListingOpen:
		l.Status = ListingWithdrawing
		return true, nil
	case ListingWithdrawing, ListingWithdrawn:
		return false, nil
	}
	return false, ErrListingNotOpen
}

// Restore は、取り消した注文の数を残りに戻す。
func (l *Listing) Restore(order Order) error {
	if order.Listing != l.ID || order.Quantity < 1 || l.Quantity-l.Remaining < order.Quantity {
		return ErrInvalidQuantity
	}
	l.Remaining += order.Quantity
	return nil
}

// CloseIfSoldOut は、残りも進行中の注文もなければ完売とする。
func (l *Listing) CloseIfSoldOut(activeOrders int) {
	if l.Status == ListingOpen && l.Remaining == 0 && activeOrders == 0 {
		l.Status = ListingSoldOut
	}
}

// ReadyToRelease は、取り下げた出品の引当を解除してよいかを返す。
func (l Listing) ReadyToRelease(activeOrders int) bool {
	return l.Status == ListingWithdrawing && activeOrders == 0
}

// FinishWithdrawal は、引当を解除できた取り下げを終える。すでに終えていればfalseを返す。
func (l *Listing) FinishWithdrawal() (bool, error) {
	switch l.Status {
	case ListingWithdrawing:
		l.Status = ListingWithdrawn
		return true, nil
	case ListingWithdrawn:
		return false, nil
	}
	return false, ErrInvalidTransition
}

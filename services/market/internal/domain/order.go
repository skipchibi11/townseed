package domain

import (
	"errors"
	"slices"
)

var ErrOrderNotFound = errors.New("order is not found")

type OrderStatus string

const (
	OrderPending          OrderStatus = "pending"           // 代金の確保待ち
	OrderFundsHeld        OrderStatus = "funds_held"        // 商品の移転待ち
	OrderGoodsTransferred OrderStatus = "goods_transferred" // 代金の支払い待ち。もう取り消せない
	OrderCompensating     OrderStatus = "compensating"      // 代金の確保の解除待ち
	OrderCompleted        OrderStatus = "completed"
	OrderCancelled        OrderStatus = "cancelled"
)

// CancelGoodsUnavailable は、商品を移転できずに取り消したことを表す。
const CancelGoodsUnavailable = "goods_unavailable"

// Order は1回の購入の申し込みと、その進行状態。
type Order struct {
	ID           OrderID
	Listing      ListingID
	Seller       PlayerID
	Item         ItemID
	Buyer        PlayerID
	Quantity     int64
	Total        Money
	Status       OrderStatus
	CancelReason string
}

// passed は、ある状態をすでに通り過ぎたとみなせる状態。
var passed = map[OrderStatus][]OrderStatus{
	OrderFundsHeld:        {OrderFundsHeld, OrderGoodsTransferred, OrderCompensating, OrderCompleted, OrderCancelled},
	OrderGoodsTransferred: {OrderGoodsTransferred, OrderCompleted},
	OrderCompensating:     {OrderCompensating, OrderCancelled},
	OrderCompleted:        {OrderCompleted},
	OrderCancelled:        {OrderCancelled},
}

// advance は、fromからtoへ進める。再送された結果で、すでに進んでいればfalseを返す。
func (o *Order) advance(from, to OrderStatus) (bool, error) {
	if o.Status == from {
		o.Status = to
		return true, nil
	}
	if slices.Contains(passed[to], o.Status) {
		return false, nil
	}
	return false, ErrInvalidTransition
}

// FundsHeld は、代金を確保できたことを記録する。
func (o *Order) FundsHeld() (bool, error) { return o.advance(OrderPending, OrderFundsHeld) }

// FundsRejected は、代金を確保できなかった注文を取り消す。
func (o *Order) FundsRejected(reason string) (bool, error) {
	if reason == "" {
		return false, ErrInvalidTransition
	}
	return o.cancel(OrderPending, reason)
}

// GoodsTransferred は、商品を移転できたことを記録する。
func (o *Order) GoodsTransferred() (bool, error) {
	return o.advance(OrderFundsHeld, OrderGoodsTransferred)
}

// GoodsRejected は、商品を移転できなかった注文の補償を始める。
func (o *Order) GoodsRejected() (bool, error) { return o.advance(OrderFundsHeld, OrderCompensating) }

// FundsReleased は、代金の確保を解除できた注文を取り消す。
func (o *Order) FundsReleased() (bool, error) {
	return o.cancel(OrderCompensating, CancelGoodsUnavailable)
}

// Paid は、代金を支払えた注文を完了する。
func (o *Order) Paid() (bool, error) { return o.advance(OrderGoodsTransferred, OrderCompleted) }

func (o *Order) cancel(from OrderStatus, reason string) (bool, error) {
	changed, err := o.advance(from, OrderCancelled)
	if changed {
		o.CancelReason = reason
	}
	return changed, err
}

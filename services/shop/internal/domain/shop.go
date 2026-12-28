// Package domain は店舗、棚への陳列、住民への販売の規則を表す。
package domain

import (
	"errors"
	"slices"
)

var (
	ErrParcelNotFound    = errors.New("parcel is not found")
	ErrShopNotFound      = errors.New("shop is not found")
	ErrNotOwner          = errors.New("player does not own this place")
	ErrNotBusiness       = errors.New("parcel is not for business")
	ErrShopExists        = errors.New("parcel already has a shop")
	ErrShopNotReady      = errors.New("shop is not ready")
	ErrInTransfer        = errors.New("parcel is being transferred")
	ErrInvalidTransition = errors.New("status cannot change as requested")
)

type (
	ParcelID string
	ShopID   string
	PlayerID string
	// Money は通貨の最小単位で表した金額。
	Money int64
)

// ShopPrice は、店舗を設置する価格。
const ShopPrice Money = 200

// Parcel は、Landの区画のうち設備に関わる部分の複製。
type Parcel struct {
	ID       ParcelID
	Owner    PlayerID
	Business bool   // 商工業地か
	Transfer string // 区画を止めている売買のID。止めていなければ空
	Version  int64
}

type ShopStatus string

const (
	ShopPending   ShopStatus = "pending"   // 代金の確保待ち
	ShopPaying    ShopStatus = "paying"    // 支払い待ち。もう取り消せず、すでに使える
	ShopReady     ShopStatus = "ready"     // 支払い済み
	ShopCancelled ShopStatus = "cancelled" // 代金を確保できなかった
	ShopRemoved   ShopStatus = "removed"   // 運営が土地を買い取り、撤去した
)

// Shop は、商工業地に設置する店舗と、その設置の進行状態。
type Shop struct {
	ID           ShopID
	Parcel       ParcelID
	Owner        PlayerID // 今の区画の所有者
	Price        Money
	Status       ShopStatus
	CancelReason string
	InTransfer   bool // 売買の手続きのために止めているか
}

// InstallShop は、店舗のない区画への設置を始める。
func (p Parcel) InstallShop(id ShopID, player PlayerID) (Shop, error) {
	if p.Owner != player {
		return Shop{}, ErrNotOwner
	}
	if !p.Business {
		return Shop{}, ErrNotBusiness
	}
	if p.Transfer != "" {
		return Shop{}, ErrInTransfer
	}
	return Shop{ID: id, Parcel: p.ID, Owner: player, Price: ShopPrice, Status: ShopPending}, nil
}

// FundsHeld は、代金を確保できた店舗を使えるようにする。
func (s *Shop) FundsHeld() (bool, error) {
	return advance(&s.Status, ShopPending, ShopPaying, ShopReady, ShopRemoved)
}

// Paid は、支払いが済んだことを記録する。
func (s *Shop) Paid() (bool, error) { return advance(&s.Status, ShopPaying, ShopReady, ShopRemoved) }

// Cancel は、代金を確保できなかった設置を取り消す。
func (s *Shop) Cancel(reason string) (bool, error) {
	if reason == "" {
		return false, ErrInvalidTransition
	}
	changed, err := advance(&s.Status, ShopPending, ShopCancelled)
	if changed {
		s.CancelReason = reason
	}
	return changed, err
}

// advance は、fromからtoへ進める。再送された結果で、すでにtoかその先にあればfalseを返す。
func advance[S comparable](status *S, from, to S, beyond ...S) (bool, error) {
	if *status == from {
		*status = to
		return true, nil
	}
	if *status == to || slices.Contains(beyond, *status) {
		return false, nil
	}
	return false, ErrInvalidTransition
}

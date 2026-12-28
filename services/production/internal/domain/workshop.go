// Package domain は加工場、レシピ、製造の規則を表す。
package domain

import (
	"errors"
	"slices"
)

var (
	ErrParcelNotFound    = errors.New("parcel is not found")
	ErrWorkshopNotFound  = errors.New("workshop is not found")
	ErrNotOwner          = errors.New("player does not own this place")
	ErrNotBusiness       = errors.New("parcel is not for business")
	ErrWorkshopExists    = errors.New("parcel already has a workshop")
	ErrWorkshopNotReady  = errors.New("workshop is not ready")
	ErrInTransfer        = errors.New("parcel is being transferred")
	ErrInvalidTransition = errors.New("status cannot change as requested")
)

type (
	ParcelID   string
	WorkshopID string
	PlayerID   string
	// Money は通貨の最小単位で表した金額。
	Money int64
)

// WorkshopPrice は、加工場を設置する価格。
const WorkshopPrice Money = 200

// Parcel は、Landの区画のうち設備に関わる部分の複製。
type Parcel struct {
	ID       ParcelID
	Owner    PlayerID
	Business bool   // 商工業地か
	Transfer string // 区画を止めている売買のID。止めていなければ空
	Version  int64
}

type WorkshopStatus string

const (
	WorkshopPending   WorkshopStatus = "pending"   // 代金の確保待ち
	WorkshopPaying    WorkshopStatus = "paying"    // 支払い待ち。もう取り消せず、すでに使える
	WorkshopReady     WorkshopStatus = "ready"     // 支払い済み
	WorkshopCancelled WorkshopStatus = "cancelled" // 代金を確保できなかった
	WorkshopRemoved   WorkshopStatus = "removed"   // 運営が土地を買い取り、撤去した
)

// Workshop は、商工業地に設置する加工場と、その設置の進行状態。
type Workshop struct {
	ID           WorkshopID
	Parcel       ParcelID
	Owner        PlayerID // 今の区画の所有者
	Price        Money
	Status       WorkshopStatus
	CancelReason string
	InTransfer   bool // 売買の手続きのために止めているか
}

// InstallWorkshop は、加工場のない区画への設置を始める。
func (p Parcel) InstallWorkshop(id WorkshopID, player PlayerID) (Workshop, error) {
	if p.Owner != player {
		return Workshop{}, ErrNotOwner
	}
	if !p.Business {
		return Workshop{}, ErrNotBusiness
	}
	if p.Transfer != "" {
		return Workshop{}, ErrInTransfer
	}
	return Workshop{ID: id, Parcel: p.ID, Owner: player, Price: WorkshopPrice, Status: WorkshopPending}, nil
}

// CheckUse は、プレイヤーがこの加工場を使えるかを確かめる。
func (w Workshop) CheckUse(player PlayerID) error {
	if w.Owner != player {
		return ErrNotOwner
	}
	if w.Status != WorkshopPaying && w.Status != WorkshopReady {
		return ErrWorkshopNotReady
	}
	if w.InTransfer {
		return ErrInTransfer
	}
	return nil
}

// FundsHeld は、代金を確保できた加工場を使えるようにする。
func (w *Workshop) FundsHeld() (bool, error) {
	return advance(&w.Status, WorkshopPending, WorkshopPaying, WorkshopReady, WorkshopRemoved)
}

// Paid は、支払いが済んだことを記録する。
func (w *Workshop) Paid() (bool, error) {
	return advance(&w.Status, WorkshopPaying, WorkshopReady, WorkshopRemoved)
}

// Cancel は、代金を確保できなかった設置を取り消す。
func (w *Workshop) Cancel(reason string) (bool, error) {
	if reason == "" {
		return false, ErrInvalidTransition
	}
	changed, err := advance(&w.Status, WorkshopPending, WorkshopCancelled)
	if changed {
		w.CancelReason = reason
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

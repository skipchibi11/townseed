// Package domain は住宅の建築、入居、家賃の規則を表す。
package domain

import (
	"errors"
	"slices"
)

var (
	ErrParcelNotFound    = errors.New("parcel is not found")
	ErrHouseNotFound     = errors.New("house is not found")
	ErrNotOwner          = errors.New("player does not own this place")
	ErrNotResidential    = errors.New("parcel is not residential")
	ErrHouseExists       = errors.New("parcel already has a house")
	ErrInTransfer        = errors.New("parcel is being transferred")
	ErrInvalidTransition = errors.New("status cannot change as requested")
)

type (
	ParcelID string
	HouseID  string
	PlayerID string
	// Money は通貨の最小単位で表した金額。
	Money int64
)

const (
	// HousePrice は、住宅を建てる価格。
	HousePrice Money = 300
	// ConstructionTime は、代金を確保してから完成するまでの時間。
	ConstructionTime = 3 * Day
)

// Parcel は、Landの区画のうち住宅に関わる部分の複製。
type Parcel struct {
	ID          ParcelID
	Owner       PlayerID
	Residential bool   // 住宅地か
	Transfer    string // 区画を止めている売買のID。止めていなければ空
	Version     int64
}

type HouseStatus string

const (
	HousePending   HouseStatus = "pending"   // 代金の確保待ち
	HouseBuilding  HouseStatus = "building"  // 建築中。もう取り消せない
	HouseCompleted HouseStatus = "completed" // 完成
	HouseCancelled HouseStatus = "cancelled" // 代金を確保できなかった
	HouseRemoved   HouseStatus = "removed"   // 運営が土地を買い取り、撤去した
)

// House は、住宅地に建てる家と、その建築の進行状態。
type House struct {
	ID           HouseID
	Parcel       ParcelID
	Owner        PlayerID // 今の区画の所有者
	Price        Money
	Status       HouseStatus
	CancelReason string
	Paid         bool     // 代金の支払いが済んだか。建築は、支払いを待たずに進む
	StartedAt    GameTime // 建築が始まるまでは0
	CompletesAt  GameTime
}

// Build は、住宅のない区画への建築を始める。
func (p Parcel) Build(id HouseID, player PlayerID) (House, error) {
	if p.Owner != player {
		return House{}, ErrNotOwner
	}
	if !p.Residential {
		return House{}, ErrNotResidential
	}
	if p.Transfer != "" {
		return House{}, ErrInTransfer
	}
	return House{ID: id, Parcel: p.ID, Owner: player, Price: HousePrice, Status: HousePending}, nil
}

// FundsHeld は、代金を確保できた住宅の建築を始める。
func (h *House) FundsHeld(now GameTime, calendar Calendar) (bool, error) {
	changed, err := advance(&h.Status, HousePending, HouseBuilding, HouseCompleted, HouseRemoved)
	if changed {
		h.StartedAt, h.CompletesAt = now, now+calendar.Work(ConstructionTime)
	}
	return changed, err
}

// Pay は、支払いが済んだことを記録する。
func (h *House) Pay() (bool, error) {
	if h.Status == HousePending || h.Status == HouseCancelled {
		return false, ErrInvalidTransition
	}
	changed := !h.Paid
	h.Paid = true
	return changed, nil
}

// Cancel は、代金を確保できなかった建築を取り消す。
func (h *House) Cancel(reason string) (bool, error) {
	if reason == "" {
		return false, ErrInvalidTransition
	}
	changed, err := advance(&h.Status, HousePending, HouseCancelled)
	if changed {
		h.CancelReason = reason
	}
	return changed, err
}

// Complete は、期限を過ぎた住宅を完成させる。
func (h *House) Complete(now GameTime) error {
	if h.Status != HouseBuilding || now < h.CompletesAt {
		return ErrInvalidTransition
	}
	h.Status = HouseCompleted
	return nil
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

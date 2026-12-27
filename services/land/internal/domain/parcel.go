// Package domain は区画と所有権の規則を表す。
package domain

import "errors"

var (
	ErrParcelNotFound = errors.New("parcel is not found")
	ErrParcelOwned    = errors.New("parcel already has an owner")
	ErrNotGrantable   = errors.New("parcel cannot be granted")
	ErrNoParcelsLeft  = errors.New("no starter parcels are left")
)

type (
	ParcelID string
	PlayerID string
	Terrain  string
)

const (
	Plain Terrain = "plain"
	Water Terrain = "water"
)

type Parcel struct {
	ID      ParcelID
	X, Y    int
	Terrain Terrain
	Starter bool // 初期付与に使う区画か
	Owner   PlayerID
	Version int64

	InPurchase bool // 購入の手続き中か
}

// GrantTo は、所有者のいない初期付与用の区画をプレイヤーに渡す。
func (p *Parcel) GrantTo(player PlayerID) error {
	if p.Terrain != Plain || !p.Starter {
		return ErrNotGrantable
	}
	if p.Owner != "" {
		return ErrParcelOwned
	}
	p.Owner = player
	p.Version++
	return nil
}

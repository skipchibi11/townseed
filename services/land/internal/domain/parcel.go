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
	// LandUse は、運営から購入するときに選ぶ使い方。所有者がいる間は変えられない。
	LandUse string
)

const (
	Plain Terrain = "plain"
	Water Terrain = "water"
)

const (
	Farmland    LandUse = "farmland"    // 農地
	Business    LandUse = "business"    // 商工業地
	Residential LandUse = "residential" // 住宅地
)

type Parcel struct {
	ID      ParcelID
	X, Y    int
	Terrain Terrain
	Starter bool // 初期付与に使う区画か
	Owner   PlayerID
	Use     LandUse // 所有者がいなければ空
	Version int64

	AskingPrice Money // 所有者が付けた売り出し価格。売り出していなければ0
	InPurchase  bool  // 購入の手続き中か

	ReferencePrice Money // 参考地価。まだ計算していなければ0
	LastSalePrice  Money // 直近の売買価格。売買されたことがなければ0
}

// GrantTo は、所有者のいない初期付与用の区画をプレイヤーに、農地として渡す。
func (p *Parcel) GrantTo(player PlayerID) error {
	if p.Terrain != Plain || !p.Starter {
		return ErrNotGrantable
	}
	if p.Owner != "" {
		return ErrParcelOwned
	}
	p.Owner, p.Use = player, Farmland
	p.Version++
	return nil
}

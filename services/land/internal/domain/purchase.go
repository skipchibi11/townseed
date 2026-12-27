package domain

import "errors"

var (
	ErrPurchaseNotFound  = errors.New("purchase is not found")
	ErrUnknownLandUse    = errors.New("land use is unknown")
	ErrNotForSale        = errors.New("parcel is not for sale")
	ErrParcelInPurchase  = errors.New("parcel is being purchased")
	ErrInvalidTransition = errors.New("purchase cannot change to the requested status")
)

type (
	PurchaseID string
	// Money は通貨の最小単位で表した金額。
	Money int64
)

// ParcelPrice は、運営が持つ区画の販売価格。
const ParcelPrice Money = 500

type PurchaseStatus string

const (
	PurchasePending   PurchaseStatus = "pending"   // 代金の確保待ち
	PurchasePaying    PurchaseStatus = "paying"    // 所有者を設定し、支払い待ち
	PurchaseCompleted PurchaseStatus = "completed" // 支払い済み
	PurchaseCancelled PurchaseStatus = "cancelled" // 代金を確保できなかった
)

// ParcelPurchase は、運営が持つ区画を代金と引き換えに取得する手続き。
type ParcelPurchase struct {
	ID           PurchaseID
	Parcel       ParcelID
	Buyer        PlayerID
	Use          LandUse
	Price        Money
	Status       PurchaseStatus
	CancelReason string
}

// CheckForSale は、運営が販売できる区画かを確かめる。
func (p Parcel) CheckForSale() error {
	switch {
	case p.Terrain != Plain || p.Starter:
		return ErrNotForSale
	case p.Owner != "":
		return ErrParcelOwned
	case p.InPurchase:
		return ErrParcelInPurchase
	}
	return nil
}

// StartPurchase は購入の手続きを始め、ほかのプレイヤーが買えないようにする。
func (p *Parcel) StartPurchase(id PurchaseID, buyer PlayerID, use LandUse) (ParcelPurchase, error) {
	if use != Farmland && use != Business {
		return ParcelPurchase{}, ErrUnknownLandUse
	}
	if err := p.CheckForSale(); err != nil {
		return ParcelPurchase{}, err
	}
	p.InPurchase = true
	return ParcelPurchase{ID: id, Parcel: p.ID, Buyer: buyer, Use: use, Price: ParcelPrice, Status: PurchasePending}, nil
}

// HandOver は、代金を確保できた購入者に区画を渡す。この後は取り消せない。
func (p *ParcelPurchase) HandOver(parcel *Parcel) error {
	if p.Status != PurchasePending || p.Parcel != parcel.ID {
		return ErrInvalidTransition
	}
	if parcel.Owner != "" {
		return ErrParcelOwned
	}
	p.Status = PurchasePaying
	parcel.Owner, parcel.Use = p.Buyer, p.Use
	parcel.InPurchase = false
	parcel.Version++
	return nil
}

// Complete は、支払いが済んだことを記録する。
func (p *ParcelPurchase) Complete() error {
	if p.Status != PurchasePaying {
		return ErrInvalidTransition
	}
	p.Status = PurchaseCompleted
	return nil
}

// Cancel は、代金を確保できなかった購入を取り消す。区画は再び販売できる。
func (p *ParcelPurchase) Cancel(reason string) error {
	if p.Status != PurchasePending || reason == "" {
		return ErrInvalidTransition
	}
	p.Status, p.CancelReason = PurchaseCancelled, reason
	return nil
}

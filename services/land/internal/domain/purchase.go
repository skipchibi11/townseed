package domain

import (
	"errors"
	"slices"
)

var (
	ErrPurchaseNotFound  = errors.New("purchase is not found")
	ErrUnknownLandUse    = errors.New("land use is unknown")
	ErrNotForSale        = errors.New("parcel is not for sale")
	ErrParcelInPurchase  = errors.New("parcel is being purchased")
	ErrTooManyParcels    = errors.New("player has too many parcels")
	ErrInvalidTransition = errors.New("purchase cannot change to the requested status")
)

type (
	PurchaseID string
	// Money は通貨の最小単位で表した金額。
	Money int64
)

// ParcelPrice は、運営が持つ区画の販売価格。
const ParcelPrice Money = 500

// MaxHoldings は、1人が購入して持てる区画の数。無償の初期区画は数えない。
const MaxHoldings = 10

// CheckHoldings は、購入した後の区画の数が上限以内かを確かめる。
func CheckHoldings(count int) error {
	if count > MaxHoldings {
		return ErrTooManyParcels
	}
	return nil
}

type PurchaseStatus string

const (
	PurchasePreparing PurchaseStatus = "preparing" // 売り手が使っていないことの確認待ち
	PurchasePending   PurchaseStatus = "pending"   // 代金の確保待ち
	PurchasePaying    PurchaseStatus = "paying"    // 所有者を変え、支払い待ち
	PurchaseCompleted PurchaseStatus = "completed" // 支払い済み
	PurchaseCancelled PurchaseStatus = "cancelled" // 使用中か、代金を確保できなかった
)

// ReasonInUse は、売り手が区画を使っていたために取り消した理由。
const ReasonInUse = "in_use"

// User は、区画を使う側のサービス。売買の前に、使用中でないことを確かめて区画を止める。
type User string

// usersOf は、その用途の区画を使うサービスを返す。
func usersOf(use LandUse) []User {
	switch use {
	case Business:
		return []User{"production", "shop"}
	case Residential:
		return []User{"building"}
	}
	return []User{"farm"}
}

// ParcelPurchase は、代金と引き換えに区画の所有者を変える手続き。
// 運営が販売する場合はSellerが、運営が買い取る場合はBuyerが空になる。
type ParcelPurchase struct {
	ID           PurchaseID
	Parcel       ParcelID
	Buyer        PlayerID
	Seller       PlayerID
	Use          LandUse
	Price        Money
	Status       PurchaseStatus
	CancelReason string
	Version      int64  // 準備を始めたときの区画の版。準備が要らなければ0
	Awaiting     []User // 使用中でないことの答えを待っている相手
}

// Requester は、手続きを申し込んだプレイヤーを返す。
func (p ParcelPurchase) Requester() PlayerID {
	if p.Buyer == "" {
		return p.Seller
	}
	return p.Buyer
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

// StartPurchase は、運営からの購入の手続きを始め、ほかのプレイヤーが買えないようにする。
func (p *Parcel) StartPurchase(id PurchaseID, buyer PlayerID, use LandUse) (ParcelPurchase, error) {
	if err := p.CheckForSale(); err != nil {
		return ParcelPurchase{}, err
	}
	if use != Farmland && use != Business && use != Residential {
		return ParcelPurchase{}, ErrUnknownLandUse
	}
	p.InPurchase = true
	return ParcelPurchase{ID: id, Parcel: p.ID, Buyer: buyer, Use: use, Price: ParcelPrice, Status: PurchasePending}, nil
}

// Checked は、相手が区画を止めたことを記録する。待っていた答えでなければfalseを返す。
func (p *ParcelPurchase) Checked(user User) bool {
	i := slices.Index(p.Awaiting, user)
	if p.Status != PurchasePreparing || i < 0 {
		return false
	}
	p.Awaiting = slices.Delete(slices.Clone(p.Awaiting), i, i+1)
	if len(p.Awaiting) == 0 {
		p.Status = PurchasePending
	}
	return true
}

// HandOver は、区画の所有者を変える。この後は取り消せない。
func (p *ParcelPurchase) HandOver(parcel *Parcel) error {
	if p.Status != PurchasePending || p.Parcel != parcel.ID {
		return ErrInvalidTransition
	}
	if parcel.Owner != p.Seller {
		return ErrParcelOwned
	}
	p.Status = PurchasePaying
	parcel.Owner, parcel.Use = p.Buyer, p.Use
	if p.Buyer == "" {
		parcel.Use = "" // 運営に戻り、次の買い手が選び直す
	}
	parcel.AskingPrice, parcel.InPurchase = 0, false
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

// Cancel は、所有者を変える前の購入を取り消す。区画は再び購入できる。
func (p *ParcelPurchase) Cancel(reason string) error {
	if (p.Status != PurchasePreparing && p.Status != PurchasePending) || reason == "" {
		return ErrInvalidTransition
	}
	p.Status, p.CancelReason = PurchaseCancelled, reason
	return nil
}

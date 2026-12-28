package domain

import "errors"

var (
	ErrNotOwner     = errors.New("player does not own this parcel")
	ErrNotSellable  = errors.New("parcel cannot be sold")
	ErrInvalidPrice = errors.New("price is invalid")
	ErrPriceChanged = errors.New("asking price has changed")
)

// BuybackPrice は、運営が区画を買い取る価格。販売価格の半額とする。
const BuybackPrice = ParcelPrice / 2

// CheckResale は、プレイヤーがこの区画を売れるかを確かめる。無償で付与した初期区画は売れない。
func (p Parcel) CheckResale(player PlayerID) error {
	switch {
	case p.Owner == "" || p.Owner != player:
		return ErrNotOwner
	case p.Starter:
		return ErrNotSellable
	case p.InPurchase:
		return ErrParcelInPurchase
	}
	return nil
}

// Offer は、価格を付けて区画を売り出す。売り出し中なら価格を変える。
func (p *Parcel) Offer(player PlayerID, price Money) error {
	if err := p.CheckResale(player); err != nil {
		return err
	}
	if price < 1 {
		return ErrInvalidPrice
	}
	p.AskingPrice = price
	return nil
}

// Withdraw は、売り出しを取り下げる。
func (p *Parcel) Withdraw(player PlayerID) error {
	if err := p.CheckResale(player); err != nil {
		return err
	}
	p.AskingPrice = 0
	return nil
}

// PriceFor は、プレイヤーが今この区画を買える価格を返す。買えなければfalseを返す。
func (p Parcel) PriceFor(player PlayerID) (Money, bool) {
	if p.CheckForSale() == nil {
		return ParcelPrice, true
	}
	if p.checkOffered(player) == nil {
		return p.AskingPrice, true
	}
	return 0, false
}

func (p Parcel) checkOffered(buyer PlayerID) error {
	switch {
	case p.Owner == "":
		return ErrNotForSale
	case p.Owner == buyer || p.AskingPrice == 0:
		return ErrParcelOwned
	case p.InPurchase:
		return ErrParcelInPurchase
	}
	return nil
}

// StartResale は、売り出し中の区画の購入を始める。priceは買い手が見た価格。
func (p *Parcel) StartResale(id PurchaseID, buyer PlayerID, price Money) (ParcelPurchase, error) {
	if err := p.checkOffered(buyer); err != nil {
		return ParcelPurchase{}, err
	}
	if price != p.AskingPrice {
		return ParcelPurchase{}, ErrPriceChanged
	}
	return p.prepare(ParcelPurchase{ID: id, Buyer: buyer, Price: price}), nil
}

// StartBuyback は、運営による買い取りを始める。
func (p *Parcel) StartBuyback(id PurchaseID, seller PlayerID) (ParcelPurchase, error) {
	if err := p.CheckResale(seller); err != nil {
		return ParcelPurchase{}, err
	}
	return p.prepare(ParcelPurchase{ID: id, Price: BuybackPrice}), nil
}

// prepare は、使う側のサービスが区画を止めるのを待つ購入を始める。
func (p *Parcel) prepare(purchase ParcelPurchase) ParcelPurchase {
	p.InPurchase = true
	p.Version++
	purchase.Parcel, purchase.Seller, purchase.Use = p.ID, p.Owner, p.Use
	purchase.Status, purchase.Version, purchase.Awaiting = PurchasePreparing, p.Version, usersOf(p.Use)
	return purchase
}

// Release は、取り消した購入のために止めた区画を、再び使えるようにする。
func (p *Parcel) Release() {
	p.InPurchase = false
	p.Version++
}

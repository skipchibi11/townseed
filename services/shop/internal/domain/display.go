package domain

import (
	"errors"
	"math"
)

var (
	ErrDisplayNotFound = errors.New("display is not found")
	ErrDisplayNotOpen  = errors.New("display is not open")
	ErrShelfOccupied   = errors.New("shelf already has a display")
	ErrInvalidDisplay  = errors.New("display is invalid")
	ErrUnknownGoods    = errors.New("item cannot be displayed")
	ErrPriceTooHigh    = errors.New("unit price is above the base price")
)

// Shelves は、1つの店舗にある棚の数。
const Shelves = 3

type (
	DisplayID     string
	DisplayStatus string
)

const (
	DisplayReserving   DisplayStatus = "reserving"   // 在庫の引当待ち
	DisplayOpen        DisplayStatus = "open"        // 販売中
	DisplayWithdrawing DisplayStatus = "withdrawing" // 途中の販売と、引当の解除待ち
	DisplayWithdrawn   DisplayStatus = "withdrawn"   // 取り下げ済み
	DisplaySoldOut     DisplayStatus = "sold_out"    // 完売
	DisplayRejected    DisplayStatus = "rejected"    // 在庫を引き当てられなかった
)

// Display は、販売価格を付けて棚に並べた商品。Remainingは、まだ売れていない数。
type Display struct {
	ID           DisplayID
	Shop         ShopID
	Player       PlayerID
	Shelf        int64 // 1から始まる棚の番号
	Item         ItemID
	UnitPrice    Money
	Quantity     int64
	Remaining    int64
	Status       DisplayStatus
	RejectReason string
}

// Place は、棚に商品を並べ始める。
func (s Shop) Place(id DisplayID, player PlayerID, shelf int64, item ItemID, unitPrice Money, quantity int64) (Display, error) {
	if s.Owner != player {
		return Display{}, ErrNotOwner
	}
	if s.Status != ShopPaying && s.Status != ShopReady {
		return Display{}, ErrShopNotReady
	}
	if s.InTransfer {
		return Display{}, ErrInTransfer
	}
	g, err := findGoods(item)
	if err != nil {
		return Display{}, err
	}
	if shelf < 1 || shelf > Shelves || unitPrice < 1 || quantity < 1 || quantity > math.MaxInt64/int64(g.BasePrice) {
		return Display{}, ErrInvalidDisplay
	}
	if unitPrice > g.BasePrice {
		return Display{}, ErrPriceTooHigh
	}
	return Display{ID: id, Shop: s.ID, Player: player, Shelf: shelf, Item: item, UnitPrice: unitPrice,
		Quantity: quantity, Remaining: quantity, Status: DisplayReserving}, nil
}

// Open は、在庫を引き当てられた商品の販売を始める。
func (d *Display) Open() (bool, error) {
	return advance(&d.Status, DisplayReserving, DisplayOpen, DisplayWithdrawing, DisplayWithdrawn, DisplaySoldOut)
}

// Reject は、在庫を引き当てられなかった陳列を終える。
func (d *Display) Reject(reason string) (bool, error) {
	if reason == "" {
		return false, ErrInvalidTransition
	}
	changed, err := advance(&d.Status, DisplayReserving, DisplayRejected)
	if changed {
		d.RejectReason = reason
	}
	return changed, err
}

// Sell は、住民が欲しい数のうち、残っている分だけを売り始める。
func (d *Display) Sell(id SaleID, purchase PurchaseID, wanted, today int64) (Sale, error) {
	quantity := min(wanted, d.Remaining)
	if d.Status != DisplayOpen || quantity < 1 {
		return Sale{}, ErrDisplayNotOpen
	}
	d.Remaining -= quantity
	total := d.UnitPrice * Money(quantity)
	return Sale{ID: id, Purchase: purchase, Display: d.ID, Player: d.Player, Quantity: quantity,
		Total: total, Tax: salesTax(total), Date: today, Status: SaleHolding}, nil
}

// Restock は、取り消した販売の商品を棚に戻す。
func (d *Display) Restock(quantity int64) error {
	if (d.Status != DisplayOpen && d.Status != DisplayWithdrawing) || quantity < 1 || quantity > d.Quantity-d.Remaining {
		return ErrInvalidTransition
	}
	d.Remaining += quantity
	return nil
}

// Withdraw は販売を止める。すでに取り下げていればfalseを返す。
func (d *Display) Withdraw(player PlayerID) (bool, error) {
	if player != d.Player {
		return false, ErrNotOwner
	}
	changed, err := advance(&d.Status, DisplayOpen, DisplayWithdrawing, DisplayWithdrawn)
	if err != nil {
		err = ErrDisplayNotOpen
	}
	return changed, err
}

// CloseIfSoldOut は、残りも途中の販売もなければ完売とし、棚を空ける。
func (d *Display) CloseIfSoldOut(pending bool) bool {
	if d.Status != DisplayOpen || d.Remaining > 0 || pending {
		return false
	}
	d.Status = DisplaySoldOut
	return true
}

// Released は、引当を解除できた取り下げを終える。
func (d *Display) Released() (bool, error) {
	return advance(&d.Status, DisplayWithdrawing, DisplayWithdrawn)
}

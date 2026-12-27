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

const (
	// Shelves は、1つの店舗にある棚の数。
	Shelves = 3
	// DailyDemand は、街の客がゲーム内の1日に、1つの棚から買う数の上限。
	DailyDemand = 5
)

type (
	DisplayID     string
	DisplayStatus string
)

const (
	DisplayReserving   DisplayStatus = "reserving"   // 在庫の引当待ち
	DisplayOpen        DisplayStatus = "open"        // 販売中
	DisplayWithdrawing DisplayStatus = "withdrawing" // 出庫待ちの販売と、引当の解除待ち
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
	VisitedDate  int64 // 街の客が最後に来た、ゲーム内の日付。並べた日には来ない
}

// Place は、棚に商品を並べ始める。
func (s Shop) Place(id DisplayID, player PlayerID, shelf int64, item ItemID, unitPrice Money, quantity int64) (Display, error) {
	if s.Owner != player {
		return Display{}, ErrNotOwner
	}
	if s.Status != ShopPaying && s.Status != ShopReady {
		return Display{}, ErrShopNotReady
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
func (d *Display) Open(today int64) (bool, error) {
	changed, err := advance(&d.Status, DisplayReserving, DisplayOpen, DisplayWithdrawing, DisplayWithdrawn, DisplaySoldOut)
	if changed {
		d.VisitedDate = today
	}
	return changed, err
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

// Visit は、前回から過ぎた日数分の街の客に、まとめて売る。
func (d *Display) Visit(id SaleID, today int64) (Sale, error) {
	days := today - d.VisitedDate
	if d.Status != DisplayOpen || d.Remaining < 1 || days < 1 {
		return Sale{}, ErrDisplayNotOpen
	}
	quantity := d.Remaining
	if days <= quantity/DailyDemand { // 掛け算があふれないよう、日数を先に比べる
		quantity = days * DailyDemand
	}
	d.Remaining -= quantity
	d.VisitedDate = today
	return Sale{ID: id, Display: d.ID, Player: d.Player, Quantity: quantity,
		Total: d.UnitPrice * Money(quantity), Date: today, Status: SaleIssuing}, nil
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

// CloseIfSoldOut は、残りも出庫待ちの販売もなければ完売とし、棚を空ける。
func (d *Display) CloseIfSoldOut(issuing bool) bool {
	if d.Status != DisplayOpen || d.Remaining > 0 || issuing {
		return false
	}
	d.Status = DisplaySoldOut
	return true
}

// Released は、引当を解除できた取り下げを終える。
func (d *Display) Released() (bool, error) {
	return advance(&d.Status, DisplayWithdrawing, DisplayWithdrawn)
}

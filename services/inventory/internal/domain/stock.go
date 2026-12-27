// Package domain は品目と在庫の規則を表す。
package domain

import (
	"errors"
	"math"
	"slices"
)

var (
	ErrInsufficientStock = errors.New("stock is insufficient")
	ErrInvalidQuantity   = errors.New("quantity is invalid")
	ErrUnknownItem       = errors.New("item is unknown")
)

type (
	PlayerID string
	ItemID   string
)

// StarterSeedQuantity は、登録時に種類ごとに付与する種の数。
const StarterSeedQuantity = 3

// goods は加工品。レシピはProductionが持つ。
var goods = []ItemID{"flour", "bread", "tomato_sauce", "vegetable_soup", "strawberry_jam"}

var crops = []string{"wheat", "tomato", "potato", "carrot", "strawberry"}

// SeedItems は種の品目をすべて返す。
func SeedItems() []ItemID {
	items := make([]ItemID, len(crops))
	for i, crop := range crops {
		items[i] = seedOf(crop)
	}
	return items
}

// KnownItem は、扱っている品目かを返す。
func KnownItem(item ItemID) bool {
	for _, crop := range crops {
		if item == ItemID(crop) || item == seedOf(crop) {
			return true
		}
	}
	return slices.Contains(goods, item)
}

// ItemsOfCrop は、Farmの作物に対応する収穫物と種の品目を返す。
func ItemsOfCrop(crop string) (produce, seed ItemID, err error) {
	for _, known := range crops {
		if crop == known {
			return ItemID(crop), seedOf(crop), nil
		}
	}
	return "", "", ErrUnknownItem
}

func seedOf(crop string) ItemID { return ItemID(crop + "_seed") }

// Stock は、あるプレイヤーが持つ、ある品目の在庫。
type Stock struct {
	Owner    PlayerID
	Item     ItemID
	OnHand   int64
	Reserved int64 // 在庫のうち引当済みの数
}

// Available は、引当済みの数を除いた使える数を返す。
func (s Stock) Available() int64 { return s.OnHand - s.Reserved }

// Receive は在庫を増やす。
func (s *Stock) Receive(quantity int64) error {
	if quantity < 1 || s.OnHand > math.MaxInt64-quantity {
		return ErrInvalidQuantity
	}
	s.OnHand += quantity
	return nil
}

// Issue は使える在庫を減らす。足りなければ何も変えない。
func (s *Stock) Issue(quantity int64) error {
	if quantity < 1 {
		return ErrInvalidQuantity
	}
	if s.Available() < quantity {
		return ErrInsufficientStock
	}
	s.OnHand -= quantity
	return nil
}

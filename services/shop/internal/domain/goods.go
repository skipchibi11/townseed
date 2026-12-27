package domain

import "slices"

type ItemID string

// Goods は、棚に並べられる加工品。BasePriceは街の客が払う上限の価格。
type Goods struct {
	Item      ItemID
	BasePrice Money
}

var goods = []Goods{
	{"flour", 22},
	{"bread", 40},
	{"tomato_sauce", 30},
	{"vegetable_soup", 45},
	{"strawberry_jam", 35},
}

// AllGoods は、棚に並べられる加工品をすべて返す。
func AllGoods() []Goods { return slices.Clone(goods) }

func findGoods(item ItemID) (Goods, error) {
	for _, g := range goods {
		if g.Item == item {
			return g, nil
		}
	}
	return Goods{}, ErrUnknownGoods
}

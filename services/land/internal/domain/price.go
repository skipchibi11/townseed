package domain

const (
	neighborhood = 2 // 地価に影響する設備までの、縦、横、斜めのマスの数

	facilityPercent    = 5
	maxFacilityPercent = 50
	housePercent       = 3
	maxHousePercent    = 30
	riverPercent       = 10
	landscapePercent   = 10 // 景観の段階が1つ上がるごと
)

// Place は、参考地価の計算に使う、区画の場所と、設備と住宅。
type Place struct {
	Parcel     ParcelID
	X, Y       int
	Terrain    Terrain
	Facilities int64 // 加工場と店舗の数
	Houses     int64 // 完成した住宅の数
	Priced     bool  // 参考地価を計算したことがあるか
}

// ReferencePrice は、場所の良さの目安になる価格。
type ReferencePrice struct {
	Parcel ParcelID
	Price  Money
}

// ReferencePrices は、川を除くすべての区画の参考地価を返す。
// 運営の販売価格を100%とし、周りの設備と住宅、隣の川、街の景観の段階（1から）に応じて加える。端数は切り捨てる。
func ReferencePrices(places []Place, stage int64) []ReferencePrice {
	at := make(map[[2]int]Place, len(places))
	for _, place := range places {
		at[[2]int{place.X, place.Y}] = place
	}
	var prices []ReferencePrice
	for _, place := range places {
		if place.Terrain != Plain {
			continue
		}
		var facilities, houses int64
		for dx := -neighborhood; dx <= neighborhood; dx++ {
			for dy := -neighborhood; dy <= neighborhood; dy++ {
				if dx != 0 || dy != 0 { // 自分の設備と住宅は、周りに含めない
					neighbor := at[[2]int{place.X + dx, place.Y + dy}]
					facilities += neighbor.Facilities
					houses += neighbor.Houses
				}
			}
		}
		percent := 100 + min(facilities*facilityPercent, maxFacilityPercent) + min(houses*housePercent, maxHousePercent) + (stage-1)*landscapePercent
		if at[[2]int{place.X - 1, place.Y}].Terrain == Water || at[[2]int{place.X + 1, place.Y}].Terrain == Water ||
			at[[2]int{place.X, place.Y - 1}].Terrain == Water || at[[2]int{place.X, place.Y + 1}].Terrain == Water {
			percent += riverPercent
		}
		prices = append(prices, ReferencePrice{place.Parcel, ParcelPrice * Money(percent) / 100})
	}
	return prices
}

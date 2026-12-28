// Package domain は、人口、満足度、需要の規則を表す。
package domain

const (
	// MinPopulation は、最初の人口と、下回らない人数。
	MinPopulation = 20
	// ResidentsPerParcel は、所有者のいる区画1つにつき増える、人口の上限。
	ResidentsPerParcel = 5
	// ResidentsPerHouse は、完成した住宅1軒につき増える、人口の上限。空き家も数える。
	ResidentsPerHouse = 15

	growAt         = 60 // 満足度がこの割合以上なら増える
	shrinkBelow    = 30 // 満足度がこの割合未満なら減る
	changePercent  = 5
	dailyAllowance = 30 // 住民1人に、1日に発行する金額
	allowanceDays  = 7  // 住民の口座に貯められる日数
	percent        = 100
)

type (
	ParcelID string
	ItemID   string
	// Money は通貨の最小単位で表した金額。
	Money int64
)

// goods は、住民が欲しがる加工品。
var goods = []ItemID{"flour", "bread", "tomato_sauce", "vegetable_soup", "strawberry_jam"}

// Demand は、1つの品目を欲しがる数。
type Demand struct {
	Item     ItemID
	Quantity int64
}

// Homes は、人口の上限を決める、所有者のいる区画と、完成した住宅の数。
type Homes struct{ Parcels, Houses int64 }

// Limit は人口の上限を返す。
func (h Homes) Limit() int64 {
	return MinPopulation + h.Parcels*ResidentsPerParcel + h.Houses*ResidentsPerHouse
}

// Census は、ゲーム内の1日の人口と買い物。Wantedは住民が欲しがった数、Boughtはそのうち買えた数。
// Hoursは、その日のうち、買い物を依頼した時間数。
type Census struct {
	Date       int64
	Population int64
	Wanted     int64
	Bought     int64
	Hours      int64
}

// FirstDay は、人口の記録を始める日を返す。
func FirstDay(date int64) Census { return Census{Date: date, Population: MinPopulation} }

// Satisfaction は、欲しかった数のうち買えた割合を、端数を切り捨てた百分率で返す。買い物の記録がなければfalseを返す。
func (c Census) Satisfaction() (int64, bool) {
	if c.Wanted < 1 {
		return 0, false
	}
	return c.Bought * percent / c.Wanted, true
}

// Next は、この日の満足度から、次の日の人口を決める。買い物の記録がなければ増減しない。
func (c Census) Next(limit int64) Census {
	population := c.Population
	change := (population*changePercent + percent - 1) / percent // 端数は切り上げる
	if c.Wanted > 0 {
		// 割合の端数で判定がずれないよう、掛け算で比べる
		switch reached := c.Bought * percent; {
		case reached >= c.Wanted*growAt:
			population += change
		case reached < c.Wanted*shrinkBelow:
			population -= change
		}
	}
	return Census{Date: c.Date + 1, Population: max(MinPopulation, min(population, limit))}
}

// Demands は、住民が1日に欲しがる数を品目ごとに返す。1人が1個を欲しがり、5品目に等しく分ける。
// 割り切れない分は、特定の品目に偏らないよう、日ごとに始まりをずらして1個ずつ加える。
func (c Census) Demands() []Demand {
	n := int64(len(goods))
	demands := make([]Demand, n)
	for i, item := range goods {
		demands[i] = Demand{item, c.Population / n}
	}
	for i := range c.Population % n {
		demands[(c.Date+i)%n].Quantity++
	}
	return demands
}

// Shop は、まだ依頼していないuntil時までの買い物で欲しい数を、品目ごとに返す。欲しい物がなければ空になる。
// 1日分を24等分した端数は、1日の合計がDemandsと一致し、品目ごとに買う時間がずれるように切り捨てる。
func (c *Census) Shop(until int64) []Demand {
	var demands []Demand
	for i, d := range c.Demands() {
		offset := HoursPerDay * int64(i) / int64(len(goods))
		by := func(hour int64) int64 { return (d.Quantity*hour + offset) / HoursPerDay }
		if quantity := by(until) - by(c.Hours); quantity > 0 {
			demands = append(demands, Demand{d.Item, quantity})
		}
	}
	c.Hours = until
	return demands
}

// Allowance は、この日に住民の口座へ発行する金額と、発行後の残高の上限を返す。
func (c Census) Allowance() (amount, limit Money) {
	amount = Money(c.Population * dailyAllowance)
	return amount, amount * allowanceDays
}

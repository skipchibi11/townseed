package domain

import (
	"testing"
	"time"
)

func TestNext(t *testing.T) {
	for _, tt := range []struct {
		name                                    string
		population, wanted, bought, limit, want int64
	}{
		{"満足度60%で増える", 100, 100, 60, 1000, 105},
		{"60%に届かなければ変わらない", 100, 1000, 599, 1000, 100},
		{"30%なら変わらない", 100, 100, 30, 1000, 100},
		{"30%未満で減る", 100, 1000, 299, 1000, 95},
		{"増える端数は切り上げる", 21, 21, 21, 1000, 23},
		{"減る端数も切り上げる", 41, 41, 0, 1000, 38},
		{"1人ずつでも増える", 20, 20, 20, 1000, 21},
		{"上限を超えない", 98, 98, 98, 100, 100},
		{"上限に達している", 100, 100, 100, 100, 100},
		{"下限を下回らない", 20, 20, 0, 1000, 20},
		{"買い物の記録がない", 50, 0, 0, 1000, 50},
	} {
		day := Census{Date: 7, Population: tt.population, Wanted: tt.wanted, Bought: tt.bought}
		if got := day.Next(tt.limit); got != (Census{Date: 8, Population: tt.want}) {
			t.Errorf("%s: got %+v, want %d", tt.name, got, tt.want)
		}
	}
}

func TestSatisfaction(t *testing.T) {
	if got, ok := (Census{Wanted: 3, Bought: 2}).Satisfaction(); got != 66 || !ok {
		t.Errorf("got %d, %v", got, ok)
	}
	if _, ok := FirstDay(1).Satisfaction(); ok {
		t.Error("satisfaction is known without shopping")
	}
}

func TestLimit(t *testing.T) {
	for homes, want := range map[Homes]int64{{}: 20, {Parcels: 3}: 35, {Houses: 2}: 50, {Parcels: 3, Houses: 2}: 65} {
		if got := homes.Limit(); got != want {
			t.Errorf("%+v: %d, want %d", homes, got, want)
		}
	}
}

func TestDemands(t *testing.T) {
	totals := map[ItemID]int64{}
	for date := range int64(5) {
		var sum int64
		for _, demand := range (Census{Date: date, Population: 23}).Demands() {
			if demand.Quantity != 4 && demand.Quantity != 5 {
				t.Errorf("day %d: %+v", date, demand)
			}
			sum += demand.Quantity
			totals[demand.Item] += demand.Quantity
		}
		if sum != 23 {
			t.Errorf("day %d: total %d, want 23", date, sum)
		}
	}
	for item, total := range totals { // 5日たつと、どの品目も同じ数になる
		if total != 23 {
			t.Errorf("%s: total %d, want 23", item, total)
		}
	}
	if len(totals) != 5 {
		t.Errorf("items = %v", totals)
	}
}

func TestAllowance(t *testing.T) {
	if amount, limit := (Census{Population: 21}).Allowance(); amount != 630 || limit != 4410 {
		t.Errorf("got %d, %d", amount, limit)
	}
}

func TestDate(t *testing.T) {
	epoch := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
	calendar := Calendar{Epoch: epoch, Rate: 24}
	for elapsed, want := range map[time.Duration]int64{-time.Hour: 0, time.Hour - time.Millisecond: 0, time.Hour: 1} {
		if got := calendar.At(epoch.Add(elapsed)).Date(); got != want {
			t.Errorf("%s: day %d, want %d", elapsed, got, want)
		}
	}
}

func TestShop(t *testing.T) {
	for _, population := range []int64{20, 23, 100, 1000} {
		day := Census{Date: 3, Population: population}
		got := map[ItemID]int64{}
		var most int64
		for hour := range HoursPerDay {
			var sum int64
			for _, d := range day.Shop(hour + 1) {
				got[d.Item] += d.Quantity
				sum += d.Quantity
			}
			most = max(most, sum)
		}
		for _, d := range day.Demands() { // 1時間ずつ買っても、1日の合計は変わらない
			if got[d.Item] != d.Quantity {
				t.Errorf("%d people bought %d %s, want %d", population, got[d.Item], d.Item, d.Quantity)
			}
		}
		if average := population / HoursPerDay; most > average+5 {
			t.Errorf("%d people bought %d in an hour, average %d", population, most, average)
		}
		if again := day.Shop(HoursPerDay); len(again) != 0 {
			t.Errorf("bought twice: %v", again)
		}
	}
	day := Census{Population: 20, Hours: 7}
	if first := day.Shop(8); len(first) > 5 || day.Hours != 8 {
		t.Errorf("got %v, %+v", first, day)
	}
}

func TestHour(t *testing.T) {
	for time, want := range map[GameTime]int64{0: 0, 3599: 0, 3600: 1, Day - 1: 23, Day: 0, 3*Day + 7200: 2} {
		if got := time.Hour(); got != want {
			t.Errorf("hour of %d = %d, want %d", time, got, want)
		}
	}
}

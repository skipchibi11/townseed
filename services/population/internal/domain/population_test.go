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
	if Limit(0) != 20 || Limit(3) != 35 {
		t.Errorf("got %d, %d", Limit(0), Limit(3))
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

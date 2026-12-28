package domain

import (
	"fmt"
	"testing"
	"time"
)

func TestReferencePrices(t *testing.T) {
	for _, tt := range []struct {
		name       string
		x, y       int
		facilities map[[2]int]int64
		houses     map[[2]int]int64
		stage      int64
		want       Money
	}{
		{"周りに何もない", 12, 5, nil, nil, 1, 500},
		{"川の隣", 9, 5, nil, nil, 1, 550},
		{"川から2マス", 10, 5, nil, nil, 1, 500},
		{"2マス以内の設備。斜めも含む", 12, 5, map[[2]int]int64{{14, 7}: 2, {12, 4}: 1}, nil, 1, 575},
		{"3マス離れた設備", 12, 5, map[[2]int]int64{{15, 5}: 2, {12, 8}: 2}, nil, 1, 500},
		{"自分の設備は数えない", 12, 5, map[[2]int]int64{{12, 5}: 2}, nil, 1, 500},
		{"設備の上限ちょうど", 12, 5, map[[2]int]int64{{11, 4}: 2, {11, 5}: 2, {11, 6}: 2, {12, 4}: 2, {12, 6}: 2}, nil, 1, 750},
		{"設備の上限を超える", 12, 5, map[[2]int]int64{{11, 4}: 2, {11, 5}: 2, {11, 6}: 2, {12, 4}: 2, {12, 6}: 2, {13, 5}: 1}, nil, 1, 750},
		{"景観が最後の段階", 12, 5, nil, nil, 4, 650},
		{"街の端", 15, 0, map[[2]int]int64{{14, 1}: 1}, nil, 2, 575},
		{"2マス以内の住宅。3マス離れた住宅と自分の住宅は数えない", 12, 5, nil, map[[2]int]int64{{14, 7}: 1, {12, 4}: 1, {15, 5}: 1, {12, 5}: 1}, 1, 530},
		{"住宅の上限", 12, 5, nil, map[[2]int]int64{{11, 3}: 1, {11, 4}: 1, {11, 5}: 1, {11, 6}: 1, {11, 7}: 1, {13, 3}: 1, {13, 4}: 1, {13, 5}: 1, {13, 6}: 1, {13, 7}: 1, {12, 4}: 1}, 1, 650},
		{"設備と住宅は別々に数える", 12, 5, map[[2]int]int64{{11, 5}: 2}, map[[2]int]int64{{13, 5}: 1}, 1, 565},
		{"すべて重なる", 9, 5, map[[2]int]int64{{10, 4}: 2, {10, 5}: 2, {10, 6}: 2, {11, 4}: 2, {11, 5}: 2}, nil, 4, 950},
	} {
		var places []Place
		for y := range 16 {
			for x := range 16 {
				place := Place{Parcel: ParcelID(fmt.Sprintf("%d,%d", x, y)), X: x, Y: y, Terrain: Plain, Facilities: tt.facilities[[2]int{x, y}], Houses: tt.houses[[2]int{x, y}]}
				if x == riverX {
					place.Terrain = Water
				}
				places = append(places, place)
			}
		}
		prices := ReferencePrices(places, tt.stage)
		if len(prices) != 240 {
			t.Fatalf("%s: %d prices, want 240", tt.name, len(prices))
		}
		for _, p := range prices {
			if p.Parcel == ParcelID(fmt.Sprintf("%d,%d", tt.x, tt.y)) && p.Price != tt.want {
				t.Errorf("%s: got %d, want %d", tt.name, p.Price, tt.want)
			}
		}
	}
}

func TestCalendar(t *testing.T) {
	epoch := time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)
	c := Calendar{Epoch: epoch, Rate: 24}
	for elapsed, want := range map[time.Duration]int64{-time.Hour: 0, 0: 0, time.Hour - time.Millisecond: 0, time.Hour: 1, 50 * time.Hour: 50} {
		if got := c.At(epoch.Add(elapsed)).Date(); got != want {
			t.Errorf("date after %v = %d, want %d", elapsed, got, want)
		}
	}
}

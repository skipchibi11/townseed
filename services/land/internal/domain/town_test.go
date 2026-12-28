package domain

import "testing"

func TestExpandIfNeeded(t *testing.T) {
	for _, tt := range []struct {
		name                            string
		expansions, startersLeft, sales int
		want                            int
	}{
		{"どちらも足りている", 0, 20, 20, 0},
		{"登録用が少ない", 0, 19, 112, 1},
		{"販売用が少ない", 1, 128, 19, 2},
		{"上限まで広がっている", 4, 0, 0, 4},
	} {
		t.Run(tt.name, func(t *testing.T) {
			town := Town{Expansions: tt.expansions}
			added := town.ExpandIfNeeded(tt.startersLeft, tt.sales)
			if town.Expansions != tt.want || (len(added) > 0) != (tt.want > tt.expansions) {
				t.Fatalf("expansions = %d with %d parcels, want %d", town.Expansions, len(added), tt.want)
			}
		})
	}
}

func TestExpansionLayout(t *testing.T) {
	town := Town{}
	seen := map[[2]int]bool{}
	starters, forSale, water := 0, 0, 0
	for range maxExpansions {
		for _, p := range town.ExpandIfNeeded(0, 0) {
			if at := [2]int{p.X, p.Y}; seen[at] || p.Y < 16 || p.Y >= 48 || p.X < 0 || p.X >= 16 {
				t.Fatalf("unexpected parcel at %v", at)
			} else {
				seen[at] = true
			}
			switch {
			case p.Terrain == Water && p.X == 8 && !p.Starter:
				water++
			case p.Terrain == Plain && p.Starter && p.X < 8:
				starters++
			case p.Terrain == Plain && !p.Starter && p.X > 8:
				forSale++
			default:
				t.Fatalf("unexpected parcel: %+v", p)
			}
		}
	}
	if starters != 4*64 || forSale != 4*56 || water != 4*8 || town.StarterParcels() != 384 {
		t.Fatalf("starters %d, for sale %d, water %d, total starters %d", starters, forSale, water, town.StarterParcels())
	}
}

func TestCheckHoldings(t *testing.T) {
	if err := CheckHoldings(MaxHoldings); err != nil {
		t.Fatal(err)
	}
	if err := CheckHoldings(MaxHoldings + 1); err != ErrTooManyParcels {
		t.Fatalf("got %v", err)
	}
}

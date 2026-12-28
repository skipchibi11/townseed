package domain

const (
	townWidth = 16
	riverX    = 8 // 川の列。左は初期付与用、右は販売用

	initialRows      = 16
	rowsPerExpansion = 8
	maxExpansions    = 4
	expandBelow      = 20 // 残りがこれより少なくなると広がる
)

// Town は街の広さ。登録用か販売用の区画の残りが少なくなると、下側へ広がる。
type Town struct {
	Expansions int
	PricedDate int64 // 参考地価を計算した、最後のゲーム内の日付。まだなければ-1
}

func (t Town) rows() int { return initialRows + rowsPerExpansion*t.Expansions }

// StarterParcels は、付与済みを含む、初期付与用の区画の数を返す。
func (t Town) StarterParcels() int64 { return int64(riverX * t.rows()) }

// ExpandIfNeeded は、所有者のいない区画の残りが少なければ街を広げ、増えた区画を返す。
func (t *Town) ExpandIfNeeded(startersLeft, forSaleLeft int) []Parcel {
	if t.Expansions >= maxExpansions || (startersLeft >= expandBelow && forSaleLeft >= expandBelow) {
		return nil
	}
	first := t.rows()
	t.Expansions++
	var parcels []Parcel
	for y := first; y < t.rows(); y++ {
		for x := range townWidth {
			parcel := Parcel{X: x, Y: y, Terrain: Plain, Starter: x < riverX}
			if x == riverX {
				parcel.Terrain = Water
			}
			parcels = append(parcels, parcel)
		}
	}
	return parcels
}

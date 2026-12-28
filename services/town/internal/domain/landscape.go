// Package domain は、街の景観の規則を表す。
package domain

// stages は、2段階目からの景観に変わる人口。
var stages = []int64{50, 150, 400}

// Landscape は、人口に応じた道の景観。Stageは、1が土の小道、2が石畳、3が街灯と花壇、4がベンチと噴水。
// NextAtは次の段階になる人口で、最後の段階では0になる。
type Landscape struct {
	Stage  int
	NextAt int64
}

// LandscapeFor は、人口から景観を決める。人口が減れば前の段階に戻る。
func LandscapeFor(population int64) Landscape {
	for i, at := range stages {
		if population < at {
			return Landscape{Stage: i + 1, NextAt: at}
		}
	}
	return Landscape{Stage: len(stages) + 1}
}

package domain

type CropID string

// Crop は栽培できる植物の種類。
type Crop struct {
	ID         CropID
	GrowthDays int64 // 成熟までのゲーム内日数
	Produce    int64 // 収穫物の数
	Seeds      int64 // 収穫時に得られる種の数
}

// 種を1つ以上返すため、市場がなくても栽培を続けられる。
var crops = []Crop{
	{ID: "carrot", GrowthDays: 1, Produce: 3, Seeds: 1},
	{ID: "potato", GrowthDays: 2, Produce: 5, Seeds: 1},
	{ID: "tomato", GrowthDays: 2, Produce: 7, Seeds: 1},
	{ID: "wheat", GrowthDays: 3, Produce: 9, Seeds: 1},
	{ID: "strawberry", GrowthDays: 4, Produce: 13, Seeds: 1},
}

// Growth は、成熟までのゲーム内の秒数を返す。
func (c Crop) Growth() GameTime { return GameTime(c.GrowthDays) * Day }

// Crops はすべての作物を、成長の早い順に返す。
func Crops() []Crop { return append([]Crop(nil), crops...) }

// FindCrop は作物を探す。なければErrUnknownCropを返す。
func FindCrop(id CropID) (Crop, error) {
	for _, crop := range crops {
		if crop.ID == id {
			return crop, nil
		}
	}
	return Crop{}, ErrUnknownCrop
}

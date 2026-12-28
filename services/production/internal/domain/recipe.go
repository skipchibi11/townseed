package domain

import (
	"errors"
	"slices"
)

var ErrUnknownRecipe = errors.New("recipe is unknown")

type (
	// ItemID はInventoryの品目。
	ItemID string
	// Ingredient は、ある品目とその数量。
	Ingredient struct {
		Item     ItemID
		Quantity int64
	}
)

// Recipe は加工品1種類の作り方。数量と時間は1回分。
type Recipe struct {
	Item        ItemID // 完成する品目
	Ingredients []Ingredient
	Output      int64
	Duration    GameTime
}

var recipes = []Recipe{
	{"flour", []Ingredient{{"wheat", 6}}, 3, Day / 2},
	{"bread", []Ingredient{{"flour", 3}}, 3, Day / 2},
	{"tomato_sauce", []Ingredient{{"tomato", 6}}, 3, Day / 2},
	{"vegetable_soup", []Ingredient{{"potato", 3}, {"carrot", 3}}, 2, Day / 2},
	{"strawberry_jam", []Ingredient{{"strawberry", 6}}, 3, Day},
}

// Recipes はすべてのレシピを返す。
func Recipes() []Recipe { return slices.Clone(recipes) }

func FindRecipe(item ItemID) (Recipe, error) {
	for _, r := range recipes {
		if r.Item == item {
			return r, nil
		}
	}
	return Recipe{}, ErrUnknownRecipe
}

// Materials は、batches回分の材料を返す。
func (r Recipe) Materials(batches int64) []Ingredient {
	materials := slices.Clone(r.Ingredients)
	for i := range materials {
		materials[i].Quantity *= batches
	}
	return materials
}

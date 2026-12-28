// Package application は、各サービスから届いた様子を集め、全員に見せる街の様子にまとめる。
package application

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/townseed/townseed/services/town/internal/domain"
)

// Field は畑の様子。作物がなければ、Crop、StartedAt、MaturesAtはnil。時刻はゲーム内の起点からの秒数。
type Field struct {
	Parcel    string  `json:"parcelId"`
	Crop      *string `json:"crop"`
	StartedAt *int64  `json:"startedAt"`
	MaturesAt *int64  `json:"maturesAt"`
	Removed   bool    `json:"removed,omitempty"` // 撤去したか
	Version   int64   `json:"version"`
}

// Workshop は加工場の様子。
type Workshop struct {
	Parcel  string `json:"parcelId"`
	Working bool   `json:"working"`
	Removed bool   `json:"removed,omitempty"` // 撤去したか
	Version int64  `json:"version"`
}

// Shop は店舗の様子。
type Shop struct {
	Parcel  string `json:"parcelId"`
	Stocked bool   `json:"stocked"`
	Visits  int64  `json:"visits"`            // 住民が買い物に来た回数の合計
	Removed bool   `json:"removed,omitempty"` // 撤去したか
	Version int64  `json:"version"`
}

// House は住宅の様子。
type House struct {
	Parcel    string `json:"parcelId"`
	Completed bool   `json:"completed"`
	Removed   bool   `json:"removed,omitempty"` // 撤去したか
	Version   int64  `json:"version"`
}

// Population は街の人口。
type Population struct {
	Population int64 `json:"population"`
	Version    int64 `json:"version"`
}

// landscapeUpdatedData は、人口から決めた景観の段階。版は人口のものを使う。
type landscapeUpdatedData struct {
	Stage   int   `json:"stage"`
	Version int64 `json:"version"`
}

// Scenery は街の様子。人口がまだ届いていなければ、Populationは0になる。
type Scenery struct {
	Population int64
	Fields     []Field
	Workshops  []Workshop
	Shops      []Shop
	Houses     []House
}

// Store は街の様子を保存する。Saveは、保存済みの版より新しいときだけ上書きする。
type Store interface {
	SaveField(ctx context.Context, field Field) error
	SaveWorkshop(ctx context.Context, workshop Workshop) error
	SaveShop(ctx context.Context, shop Shop) error
	SaveHouse(ctx context.Context, house House) error
	// SavePopulation は、人口を上書きしたときだけ、eventも同時に記録する。
	SavePopulation(ctx context.Context, population Population, event Event) error
	Scenery(ctx context.Context) (Scenery, error)
}

// Clock は現在時刻を返す。
type Clock func() time.Time

type Service struct {
	store Store
	now   Clock
}

func NewService(store Store, now Clock) *Service { return &Service{store, now} }

func (s *Service) Scenery(ctx context.Context) (Scenery, error) { return s.store.Scenery(ctx) }

// Landscape は、道の景観を返す。
func (s Scenery) Landscape() domain.Landscape { return domain.LandscapeFor(s.Population) }

// HandleEvent は、設備の様子と人口の変更を保存する。関係のない種類は無視する。
func (s *Service) HandleEvent(ctx context.Context, event InboundEvent) error {
	switch event.Type {
	case "farm.field_updated.v1":
		return save(ctx, event, s.store.SaveField, func(f Field) int64 { return f.Version })
	case "production.workshop_updated.v1":
		return save(ctx, event, s.store.SaveWorkshop, func(w Workshop) int64 { return w.Version })
	case "shop.shop_updated.v1":
		return save(ctx, event, s.store.SaveShop, func(s Shop) int64 { return s.Version })
	case "building.house_updated.v1":
		return save(ctx, event, s.store.SaveHouse, func(h House) int64 { return h.Version })
	case "population.population_updated.v1":
		return save(ctx, event, s.savePopulation, func(p Population) int64 { return p.Version })
	}
	return nil
}

// savePopulation は人口を保存し、景観の段階を知らせる。通知が失われても次の日に追いつくよう、段階が変わらなくても知らせる。
func (s *Service) savePopulation(ctx context.Context, p Population) error {
	data := landscapeUpdatedData{domain.LandscapeFor(p.Population).Stage, p.Version}
	return s.store.SavePopulation(ctx, p, newEvent(ctx, s.now(), "town.landscape_updated.v1", "town", data))
}

func save[T any](ctx context.Context, event InboundEvent, store func(context.Context, T) error, version func(T) int64) error {
	var data T
	if err := json.Unmarshal(event.Data, &data); err != nil {
		return err
	}
	if version(data) < 1 {
		return errors.New("version is invalid")
	}
	return store(ctx, data)
}

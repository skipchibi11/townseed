// Package domain は畑、栽培、ゲーム内時間の規則を表す。
package domain

import "errors"

var (
	ErrUnknownCrop      = errors.New("crop is unknown")
	ErrParcelNotFound   = errors.New("parcel is not found")
	ErrFieldNotFound    = errors.New("field is not found")
	ErrPlantingNotFound = errors.New("planting is not found")
	ErrNotCultivator    = errors.New("player does not cultivate this parcel")
	ErrNotFarmland      = errors.New("parcel is not farmland")
	ErrFieldOccupied    = errors.New("field already has a planting")
	ErrNotMature        = errors.New("planting is not mature")
)

type (
	ParcelID   string
	FieldID    string
	PlantingID string
	PlayerID   string
)

type PlantingStatus string

const (
	AwaitingSeed PlantingStatus = "awaiting_seed" // 種の確保待ち
	Growing      PlantingStatus = "growing"
	Harvested    PlantingStatus = "harvested"
	Rejected     PlantingStatus = "rejected" // 種がなく取り消した
)

// Planting は種まきから収穫までの1回の過程。
type Planting struct {
	ID        PlantingID
	Crop      CropID
	Player    PlayerID
	Status    PlantingStatus
	StartedAt GameTime // 成長を始めるまでは0
	MaturesAt GameTime
}

// IsMature は収穫できるかを返す。
func (p Planting) IsMature(now GameTime) bool { return p.Status == Growing && p.MaturesAt <= now }

// Field は区画の上に作る、栽培の場所。
type Field struct {
	ID         FieldID
	Parcel     ParcelID
	Cultivator PlayerID
	Current    *Planting // 進行中の栽培。なければnil
}

// RequestPlanting は、種の確保を待つ栽培を始める。
func (f *Field) RequestPlanting(player PlayerID, id PlantingID, crop Crop) error {
	if f.Cultivator != player {
		return ErrNotCultivator
	}
	if f.Current != nil {
		return ErrFieldOccupied
	}
	f.Current = &Planting{ID: id, Crop: crop.ID, Player: player, Status: AwaitingSeed}
	return nil
}

// ConfirmSeed は種を確保できた栽培の成長を始める。
func (p *Planting) ConfirmSeed(now GameTime) error {
	if p.Status != AwaitingSeed {
		return nil // すでに結果が決まっている
	}
	crop, err := FindCrop(p.Crop)
	if err != nil {
		return err
	}
	p.Status = Growing
	p.StartedAt = now
	p.MaturesAt = now + GameTime(crop.GrowthDays)*Day
	return nil
}

// RejectSeed は種を確保できなかった栽培を取り消す。
func (p *Planting) RejectSeed() {
	if p.Status == AwaitingSeed {
		p.Status = Rejected
	}
}

// Harvest は成熟した栽培を終え、収穫した作物を返す。
func (f *Field) Harvest(player PlayerID, now GameTime) (Crop, error) {
	if f.Cultivator != player {
		return Crop{}, ErrNotCultivator
	}
	if f.Current == nil || !f.Current.IsMature(now) {
		return Crop{}, ErrNotMature
	}
	crop, err := FindCrop(f.Current.Crop)
	if err != nil {
		return Crop{}, err
	}
	f.Current.Status = Harvested
	return crop, nil
}

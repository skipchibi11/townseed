package application

import (
	"context"

	"github.com/townseed/townseed/services/land/internal/domain"
)

type townExpandedData struct {
	StarterParcels int64 `json:"starterParcels"`
}

// ExpandTown は、区画の残りが少なければ街を広げ、広げたかを返す。
func (s *Service) ExpandTown(ctx context.Context) (expanded bool, err error) {
	err = s.store.InTx(ctx, func(tx Tx) error {
		town, err := tx.LockTown(ctx)
		if err != nil {
			return err
		}
		starters, forSale, err := tx.CountUnowned(ctx)
		if err != nil {
			return err
		}
		added := town.ExpandIfNeeded(starters, forSale)
		if expanded = len(added) > 0; !expanded {
			return nil
		}
		if err := tx.SaveTown(ctx, town); err != nil {
			return err
		}
		if err := tx.AddParcels(ctx, added); err != nil {
			return err
		}
		return s.announceTown(ctx, tx, town)
	})
	return expanded, err
}

// AnnounceTown は、今の街の広さを知らせる。過去の通知が失われていても、受信側が追いつけるようにする。
func (s *Service) AnnounceTown(ctx context.Context) error {
	return s.store.InTx(ctx, func(tx Tx) error {
		town, err := tx.LockTown(ctx)
		if err != nil {
			return err
		}
		return s.announceTown(ctx, tx, town)
	})
}

func (s *Service) announceTown(ctx context.Context, tx Tx, town domain.Town) error {
	return tx.AppendEvent(ctx, newEvent(ctx, s.now(), "land.town_expanded.v1", "town", townExpandedData{town.StarterParcels()}))
}

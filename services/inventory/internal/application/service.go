// Package application はInventoryサービスのユースケースを提供する。
package application

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/townseed/townseed/services/inventory/internal/domain"
)

// Clock は現在時刻を返す。
type Clock func() time.Time

type Store interface {
	InTx(ctx context.Context, fn func(Tx) error) error
	// ListStocks は1個以上ある在庫を返す。
	ListStocks(ctx context.Context, owner domain.PlayerID) ([]domain.Stock, error)
}

type Tx interface {
	MarkProcessed(ctx context.Context, eventID string) (bool, error)
	// AddStarterGrant は、付与済みならfalseを返す。
	AddStarterGrant(ctx context.Context, player domain.PlayerID) (bool, error)
	// LockStock は在庫をロックして返す。まだなければ0個の在庫を作る。
	LockStock(ctx context.Context, owner domain.PlayerID, item domain.ItemID) (domain.Stock, error)
	SaveStock(ctx context.Context, stock domain.Stock, movement Movement) error
	// SaveReserved は引当数だけを保存する。在庫数は変わらないため、履歴を残さない。
	SaveReserved(ctx context.Context, stock domain.Stock) error
	// LockReservation は、引当がなければfalseを返す。
	LockReservation(ctx context.Context, id domain.ReservationID) (domain.Reservation, bool, error)
	AddReservation(ctx context.Context, reservation domain.Reservation) error
	SaveReservation(ctx context.Context, reservation domain.Reservation) error
	// FindTransfer は、移転がなければfalseを返す。
	FindTransfer(ctx context.Context, id domain.TransferID) (domain.Transfer, bool, error)
	AddTransfer(ctx context.Context, transfer domain.Transfer) error
	// FindIssue は、断ったものも含めて出庫を返す。なければfalseを返す。
	FindIssue(ctx context.Context, id domain.IssueID) (domain.Issue, bool, error)
	AddIssue(ctx context.Context, issue domain.Issue) error
	// FindReservedIssue は、引当済みの在庫の出庫がなければfalseを返す。
	FindReservedIssue(ctx context.Context, id domain.IssueID) (domain.ReservedIssue, bool, error)
	AddReservedIssue(ctx context.Context, issue domain.ReservedIssue) error
	// FindReceipt は、入庫がなければfalseを返す。
	FindReceipt(ctx context.Context, id domain.ReceiptID) (domain.Receipt, bool, error)
	AddReceipt(ctx context.Context, receipt domain.Receipt) error
	AppendEvent(ctx context.Context, event Event) error
}

// Movement は入出庫の履歴1件。Quantityは入庫なら正、出庫なら負。
type Movement struct {
	Quantity   int64
	Reason     string
	EventID    string
	OccurredAt time.Time
}

type Service struct {
	store Store
	now   Clock
}

func NewService(store Store, now Clock) *Service { return &Service{store, now} }

func (s *Service) ListStocks(ctx context.Context, owner domain.PlayerID) ([]domain.Stock, error) {
	return s.store.ListStocks(ctx, owner)
}

type registeredData struct {
	PlayerID domain.PlayerID `json:"playerId"`
}

type plantingRequestedData struct {
	PlantingID string          `json:"plantingId"`
	PlayerID   domain.PlayerID `json:"playerId"`
	Crop       string          `json:"crop"`
}

type cropHarvestedData struct {
	PlantingID string          `json:"plantingId"`
	PlayerID   domain.PlayerID `json:"playerId"`
	Crop       string          `json:"crop"`
	Produce    int64           `json:"produce"`
	Seeds      int64           `json:"seeds"`
}

type seedResultData struct {
	PlantingID string `json:"plantingId"`
}

// HandleEvent は他サービスのイベントと依頼を処理する。関係のない種類は無視する。
func (s *Service) HandleEvent(ctx context.Context, event InboundEvent) error {
	switch event.Type {
	case "player.registered.v1":
		return handle(ctx, s, event, func(tx Tx, data registeredData) error {
			return s.grantStarterSeeds(ctx, tx, event, data.PlayerID)
		})
	case "farm.planting_requested.v1":
		return handle(ctx, s, event, func(tx Tx, data plantingRequestedData) error {
			return s.consumeSeed(ctx, tx, event, data)
		})
	case "farm.crop_harvested.v1":
		return handle(ctx, s, event, func(tx Tx, data cropHarvestedData) error {
			return s.receiveHarvest(ctx, tx, event, data)
		})
	case "inventory.reservation_requested.v1":
		return handle(ctx, s, event, func(tx Tx, data reservationRequestedData) error {
			return s.placeReservation(ctx, tx, data)
		})
	case "inventory.transfer_requested.v1":
		return handle(ctx, s, event, func(tx Tx, data transferRequestedData) error {
			return s.transfer(ctx, tx, event, data)
		})
	case "inventory.release_requested.v1":
		return handle(ctx, s, event, func(tx Tx, data reservationData) error {
			return s.releaseReservation(ctx, tx, data.ReservationID)
		})
	case "inventory.issue_requested.v1":
		return handle(ctx, s, event, func(tx Tx, data issueRequestedData) error {
			return s.issue(ctx, tx, event, data)
		})
	case "inventory.reserved_issue_requested.v1":
		return handle(ctx, s, event, func(tx Tx, data reservedIssueRequestedData) error {
			return s.issueReserved(ctx, tx, event, data)
		})
	case "inventory.receipt_requested.v1":
		return handle(ctx, s, event, func(tx Tx, data receiptRequestedData) error {
			return s.receiveRequested(ctx, tx, event, data)
		})
	}
	return nil
}

// handle は、未処理のイベントだけをfnに渡し、処理済みの記録と結果を同時に確定する。
func handle[T any](ctx context.Context, s *Service, event InboundEvent, fn func(Tx, T) error) error {
	var data T
	if err := json.Unmarshal(event.Data, &data); err != nil {
		return err
	}
	return s.store.InTx(ctx, func(tx Tx) error {
		if first, err := tx.MarkProcessed(ctx, event.ID); err != nil || !first {
			return err
		}
		return fn(tx, data)
	})
}

func (s *Service) grantStarterSeeds(ctx context.Context, tx Tx, event InboundEvent, player domain.PlayerID) error {
	if player == "" {
		return errors.New("playerId is empty")
	}
	if first, err := tx.AddStarterGrant(ctx, player); err != nil || !first {
		return err
	}
	for _, seed := range domain.SeedItems() {
		if err := s.receive(ctx, tx, event, player, seed, domain.StarterSeedQuantity, "starter_grant"); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) consumeSeed(ctx context.Context, tx Tx, event InboundEvent, data plantingRequestedData) error {
	_, seed, err := domain.ItemsOfCrop(data.Crop)
	if err != nil {
		return err
	}
	stock, err := tx.LockStock(ctx, data.PlayerID, seed)
	if err != nil {
		return err
	}
	result := "inventory.seed_consumed.v1"
	switch err := stock.Issue(1); {
	case errors.Is(err, domain.ErrInsufficientStock):
		result = "inventory.seed_rejected.v1"
	case err != nil:
		return err
	default:
		if err := tx.SaveStock(ctx, stock, Movement{-1, "planting", event.ID, s.now()}); err != nil {
			return err
		}
	}
	return tx.AppendEvent(ctx, newEvent(ctx, s.now(), result, data.PlantingID, seedResultData{data.PlantingID}))
}

func (s *Service) receiveHarvest(ctx context.Context, tx Tx, event InboundEvent, data cropHarvestedData) error {
	produce, seed, err := domain.ItemsOfCrop(data.Crop)
	if err != nil {
		return err
	}
	if err := s.receive(ctx, tx, event, data.PlayerID, produce, data.Produce, "harvest"); err != nil {
		return err
	}
	return s.receive(ctx, tx, event, data.PlayerID, seed, data.Seeds, "harvest")
}

func (s *Service) receive(ctx context.Context, tx Tx, event InboundEvent, player domain.PlayerID, item domain.ItemID, quantity int64, reason string) error {
	stock, err := tx.LockStock(ctx, player, item)
	if err != nil {
		return err
	}
	if err := stock.Receive(quantity); err != nil {
		return err
	}
	return tx.SaveStock(ctx, stock, Movement{quantity, reason, event.ID, s.now()})
}

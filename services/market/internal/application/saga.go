package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/townseed/townseed/services/market/internal/domain"
)

// 出品IDを引当のIDに、注文IDを代金の確保と移転のIDに使う。

type payeeData struct {
	Kind     string          `json:"kind"`
	PlayerID domain.PlayerID `json:"playerId"`
}

type holdRequestedData struct {
	HoldID  domain.OrderID  `json:"holdId"`
	PayerID domain.PlayerID `json:"payerId"`
	Payee   payeeData       `json:"payee"`
	Amount  domain.Money    `json:"amount"`
	Purpose string          `json:"purpose"`
}

type holdData struct {
	HoldID domain.OrderID `json:"holdId"`
}

type holdRejectedData struct {
	HoldID domain.OrderID `json:"holdId"`
	Reason string         `json:"reason"`
}

type reservationRequestedData struct {
	ReservationID domain.ListingID `json:"reservationId"`
	OwnerID       domain.PlayerID  `json:"ownerId"`
	Item          domain.ItemID    `json:"item"`
	Quantity      int64            `json:"quantity"`
}

type reservationData struct {
	ReservationID domain.ListingID `json:"reservationId"`
}

type reservationRejectedData struct {
	ReservationID domain.ListingID `json:"reservationId"`
	Reason        string           `json:"reason"`
}

type transferRequestedData struct {
	TransferID    domain.OrderID   `json:"transferId"`
	ReservationID domain.ListingID `json:"reservationId"`
	RecipientID   domain.PlayerID  `json:"recipientId"`
	Quantity      int64            `json:"quantity"`
}

type transferData struct {
	TransferID    domain.OrderID   `json:"transferId"`
	ReservationID domain.ListingID `json:"reservationId"`
}

type transferRejectedData struct {
	TransferID    domain.OrderID   `json:"transferId"`
	ReservationID domain.ListingID `json:"reservationId"`
	Reason        string           `json:"reason"`
}

// HandleEvent は、WalletとInventoryの結果を受けて出品と注文を進める。関係のない種類は無視する。
func (s *Service) HandleEvent(ctx context.Context, event InboundEvent) error {
	switch event.Type {
	case "inventory.reservation_placed.v1":
		return handle(ctx, s, event, func(tx Tx, data reservationData) error {
			return s.updateListing(ctx, tx, data.ReservationID, (*domain.Listing).Open)
		})
	case "inventory.reservation_rejected.v1":
		return handle(ctx, s, event, func(tx Tx, data reservationRejectedData) error {
			return s.updateListing(ctx, tx, data.ReservationID, func(l *domain.Listing) (bool, error) { return l.Reject(data.Reason) })
		})
	case "inventory.reservation_released.v1":
		return handle(ctx, s, event, func(tx Tx, data reservationData) error {
			return s.updateListing(ctx, tx, data.ReservationID, (*domain.Listing).FinishWithdrawal)
		})
	case "wallet.hold_placed.v1":
		return handle(ctx, s, event, func(tx Tx, data holdData) error {
			return s.updateOrder(ctx, tx, data.HoldID, (*domain.Order).FundsHeld)
		})
	case "wallet.hold_rejected.v1":
		return handle(ctx, s, event, func(tx Tx, data holdRejectedData) error {
			return s.updateOrder(ctx, tx, data.HoldID, func(o *domain.Order) (bool, error) { return o.FundsRejected(data.Reason) })
		})
	case "inventory.transfer_completed.v1":
		return handle(ctx, s, event, func(tx Tx, data transferData) error {
			return s.updateOrder(ctx, tx, data.TransferID, (*domain.Order).GoodsTransferred)
		})
	case "inventory.transfer_rejected.v1":
		return handle(ctx, s, event, func(tx Tx, data transferRejectedData) error {
			return s.updateOrder(ctx, tx, data.TransferID, (*domain.Order).GoodsRejected)
		})
	case "wallet.hold_settled.v1":
		return handle(ctx, s, event, func(tx Tx, data holdData) error {
			return s.updateOrder(ctx, tx, data.HoldID, (*domain.Order).Paid)
		})
	case "wallet.hold_released.v1":
		return handle(ctx, s, event, func(tx Tx, data holdData) error {
			return s.updateOrder(ctx, tx, data.HoldID, (*domain.Order).FundsReleased)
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

// updateListing は出品を変える。結果はすべての依頼元に届くため、知らないIDは無視する。
func (s *Service) updateListing(ctx context.Context, tx Tx, id domain.ListingID, change func(*domain.Listing) (bool, error)) error {
	listing, err := tx.LockListing(ctx, id)
	if errors.Is(err, domain.ErrListingNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	changed, err := change(&listing)
	if err != nil {
		return fmt.Errorf("listing %s is %s: %w", id, listing.Status, err)
	}
	if !changed {
		return nil
	}
	return tx.SaveListing(ctx, listing, s.now())
}

// updateOrder は注文を次の状態へ進め、次の依頼を送る。終わった注文なら、出品の残りと状態も改める。
func (s *Service) updateOrder(ctx context.Context, tx Tx, id domain.OrderID, change func(*domain.Order) (bool, error)) error {
	order, err := tx.FindOrder(ctx, id)
	if errors.Is(err, domain.ErrOrderNotFound) {
		return nil // Landなど、ほかの依頼元への結果
	}
	if err != nil {
		return err
	}
	listing, err := tx.LockListing(ctx, order.Listing)
	if err != nil {
		return err
	}
	// ロックを待つ間に変わった可能性があるため、ロックした後に読み直す
	if order, err = tx.FindOrder(ctx, id); err != nil {
		return err
	}
	changed, err := change(&order)
	if err != nil {
		return fmt.Errorf("order %s is %s: %w", id, order.Status, err)
	}
	if !changed {
		return nil
	}
	if err := tx.SaveOrder(ctx, order, s.now()); err != nil {
		return err
	}
	switch order.Status {
	case domain.OrderCancelled:
		if err := listing.Restore(order); err != nil {
			return err
		}
		return s.saveAndSettleListing(ctx, tx, &listing)
	case domain.OrderCompleted:
		return s.saveAndSettleListing(ctx, tx, &listing)
	}
	return s.requestForOrder(ctx, tx, order)
}

// requestForListing は、出品の状態に応じて、引当か解除をInventoryに依頼する。
func (s *Service) requestForListing(ctx context.Context, tx Tx, l domain.Listing) error {
	switch l.Status {
	case domain.ListingReserving:
		return s.request(ctx, tx, "inventory.reservation_requested.v1", string(l.ID), reservationRequestedData{l.ID, l.Seller, l.Item, l.Quantity})
	case domain.ListingWithdrawing:
		return s.request(ctx, tx, "inventory.release_requested.v1", string(l.ID), reservationData{l.ID})
	}
	return fmt.Errorf("listing %s is %s and has nothing to request", l.ID, l.Status)
}

// requestForOrder は、注文の状態に応じて、次の処理をWalletかInventoryに依頼する。
func (s *Service) requestForOrder(ctx context.Context, tx Tx, o domain.Order) error {
	switch o.Status {
	case domain.OrderPending:
		return s.request(ctx, tx, "wallet.hold_requested.v1", string(o.ID),
			holdRequestedData{o.ID, o.Buyer, payeeData{"player", o.Seller}, o.Total, "goods_purchase"})
	case domain.OrderFundsHeld:
		return s.request(ctx, tx, "inventory.transfer_requested.v1", string(o.Listing),
			transferRequestedData{o.ID, o.Listing, o.Buyer, o.Quantity})
	case domain.OrderGoodsTransferred:
		return s.request(ctx, tx, "wallet.settlement_requested.v1", string(o.ID), holdData{o.ID})
	case domain.OrderCompensating:
		return s.request(ctx, tx, "wallet.release_requested.v1", string(o.ID), holdData{o.ID})
	}
	return fmt.Errorf("order %s is %s and has nothing to request", o.ID, o.Status)
}

func (s *Service) request(ctx context.Context, tx Tx, eventType, aggregateID string, data any) error {
	return tx.AppendEvent(ctx, newEvent(ctx, s.now(), eventType, aggregateID, data))
}

// ResendStalled は、結果が届かない依頼を同じIDで再送し、その件数を返す。
func (s *Service) ResendStalled(ctx context.Context) (count int, err error) {
	before := s.now().Add(-StalledAfter)
	err = s.store.InTx(ctx, func(tx Tx) error {
		listings, err := tx.LockStalledListings(ctx, before, resendLimit)
		if err != nil {
			return err
		}
		for _, listing := range listings {
			if err := tx.SaveListing(ctx, listing, s.now()); err != nil {
				return err
			}
			if err := s.requestForListing(ctx, tx, listing); err != nil {
				return err
			}
		}
		count += len(listings)
		return nil
	})
	if err != nil {
		return 0, err
	}
	err = s.store.InTx(ctx, func(tx Tx) error {
		orders, err := tx.LockStalledOrders(ctx, before, resendLimit)
		if err != nil {
			return err
		}
		for _, order := range orders {
			if err := tx.SaveOrder(ctx, order, s.now()); err != nil {
				return err
			}
			if err := s.requestForOrder(ctx, tx, order); err != nil {
				return err
			}
		}
		count += len(orders)
		return nil
	})
	return count, err
}

package application

import (
	"context"
	"errors"
	"fmt"

	"github.com/townseed/townseed/services/inventory/internal/domain"
)

type reservationRequestedData struct {
	ReservationID domain.ReservationID `json:"reservationId"`
	OwnerID       domain.PlayerID      `json:"ownerId"`
	Item          domain.ItemID        `json:"item"`
	Quantity      int64                `json:"quantity"`
}

type transferRequestedData struct {
	TransferID    domain.TransferID    `json:"transferId"`
	ReservationID domain.ReservationID `json:"reservationId"`
	RecipientID   domain.PlayerID      `json:"recipientId"`
	Quantity      int64                `json:"quantity"`
}

type reservationData struct {
	ReservationID domain.ReservationID `json:"reservationId"`
}

type reservationRejectedData struct {
	ReservationID domain.ReservationID `json:"reservationId"`
	Reason        domain.RejectReason  `json:"reason"`
}

type transferData struct {
	TransferID    domain.TransferID    `json:"transferId"`
	ReservationID domain.ReservationID `json:"reservationId"`
}

type transferRejectedData struct {
	TransferID    domain.TransferID    `json:"transferId"`
	ReservationID domain.ReservationID `json:"reservationId"`
	Reason        domain.RejectReason  `json:"reason"`
}

func (s *Service) placeReservation(ctx context.Context, tx Tx, data reservationRequestedData) error {
	reservation, err := domain.NewReservation(domain.ReservationTerms{
		ID: data.ReservationID, Owner: data.OwnerID, Item: data.Item, Quantity: data.Quantity,
	})
	if err != nil {
		return err
	}
	existing, found, err := tx.LockReservation(ctx, reservation.ID)
	if err != nil {
		return err
	}
	if found {
		// 別のイベントとして再送された依頼には、最初の結果をもう一度知らせる
		if existing.ReservationTerms != reservation.ReservationTerms {
			return fmt.Errorf("reservation %s was requested with different terms", reservation.ID)
		}
		return s.announcePlacement(ctx, tx, existing)
	}
	if !domain.KnownItem(reservation.Item) {
		reservation.Reject(domain.RejectUnknownItem)
	} else {
		stock, err := tx.LockStock(ctx, reservation.Owner, reservation.Item)
		if err != nil {
			return err
		}
		switch err := stock.Reserve(reservation.Quantity); {
		case errors.Is(err, domain.ErrInsufficientStock):
			reservation.Reject(domain.RejectInsufficientStock)
		case err != nil:
			return err
		default:
			if err := tx.SaveReserved(ctx, stock); err != nil {
				return err
			}
		}
	}
	if err := tx.AddReservation(ctx, reservation); err != nil {
		return err
	}
	return s.announcePlacement(ctx, tx, reservation)
}

// announcePlacement は、引き当てられたかどうかを知らせる。移転や解除の後でも、引き当てた事実は変わらない。
func (s *Service) announcePlacement(ctx context.Context, tx Tx, r domain.Reservation) error {
	if r.Status == domain.ReservationRejected {
		return s.announce(ctx, tx, "inventory.reservation_rejected.v1", r.ID, reservationRejectedData{r.ID, r.RejectReason})
	}
	return s.announce(ctx, tx, "inventory.reservation_placed.v1", r.ID, reservationData{r.ID})
}

func (s *Service) transfer(ctx context.Context, tx Tx, event InboundEvent, data transferRequestedData) error {
	// 同じ引当の移転と解除は、このロックで1つずつ処理する
	reservation, err := lockReservation(ctx, tx, data.ReservationID)
	if err != nil {
		return err
	}
	transfer := domain.Transfer{ID: data.TransferID, Reservation: reservation.ID, Recipient: data.RecipientID, Quantity: data.Quantity}
	existing, found, err := tx.FindTransfer(ctx, transfer.ID)
	if err != nil {
		return err
	}
	if found {
		transfer.Completed = existing.Completed
		if existing != transfer {
			return fmt.Errorf("transfer %s was requested with different terms", transfer.ID)
		}
		return s.announceTransfer(ctx, tx, existing)
	}
	switch err := reservation.CheckTransfer(transfer.Recipient, transfer.Quantity); {
	case errors.Is(err, domain.ErrInsufficientReservation):
	case err != nil:
		return err
	default:
		if err := s.moveStock(ctx, tx, event, &reservation, transfer); err != nil {
			return err
		}
		transfer.Completed = true
	}
	if err := tx.AddTransfer(ctx, transfer); err != nil {
		return err
	}
	return s.announceTransfer(ctx, tx, transfer)
}

func (s *Service) moveStock(ctx context.Context, tx Tx, event InboundEvent, reservation *domain.Reservation, transfer domain.Transfer) error {
	// 常にプレイヤーIDの順でロックし、互いに売買しても待ち合わないようにする
	stocks := map[domain.PlayerID]*domain.Stock{}
	for _, player := range []domain.PlayerID{min(reservation.Owner, transfer.Recipient), max(reservation.Owner, transfer.Recipient)} {
		stock, err := tx.LockStock(ctx, player, reservation.Item)
		if err != nil {
			return err
		}
		stocks[player] = &stock
	}
	from, to := stocks[reservation.Owner], stocks[transfer.Recipient]
	if err := reservation.Transfer(from, to, transfer.Quantity); err != nil {
		return err
	}
	if err := tx.SaveStock(ctx, *from, Movement{-transfer.Quantity, "transfer", event.ID, s.now()}); err != nil {
		return err
	}
	if err := tx.SaveStock(ctx, *to, Movement{transfer.Quantity, "transfer", event.ID, s.now()}); err != nil {
		return err
	}
	return tx.SaveReservation(ctx, *reservation)
}

func (s *Service) announceTransfer(ctx context.Context, tx Tx, t domain.Transfer) error {
	if !t.Completed {
		return s.announce(ctx, tx, "inventory.transfer_rejected.v1", t.Reservation,
			transferRejectedData{t.ID, t.Reservation, domain.RejectInsufficientReservation})
	}
	return s.announce(ctx, tx, "inventory.transfer_completed.v1", t.Reservation, transferData{t.ID, t.Reservation})
}

func (s *Service) releaseReservation(ctx context.Context, tx Tx, id domain.ReservationID) error {
	reservation, err := lockReservation(ctx, tx, id)
	if err != nil {
		return err
	}
	if reservation.Status == domain.ReservationRejected {
		return fmt.Errorf("reservation %s is rejected: %w", id, domain.ErrInvalidTransition)
	}
	stock, err := tx.LockStock(ctx, reservation.Owner, reservation.Item)
	if err != nil {
		return err
	}
	changed, err := reservation.Release(&stock)
	if err != nil {
		return err
	}
	if changed {
		if err := tx.SaveReserved(ctx, stock); err != nil {
			return err
		}
		if err := tx.SaveReservation(ctx, reservation); err != nil {
			return err
		}
	}
	return s.announce(ctx, tx, "inventory.reservation_released.v1", id, reservationData{id})
}

func lockReservation(ctx context.Context, tx Tx, id domain.ReservationID) (domain.Reservation, error) {
	reservation, found, err := tx.LockReservation(ctx, id)
	if err == nil && !found {
		// 引当の依頼より先に届いた場合は、再配信で処理する
		err = fmt.Errorf("reservation %s is not found", id)
	}
	return reservation, err
}

func (s *Service) announce(ctx context.Context, tx Tx, eventType string, id domain.ReservationID, data any) error {
	return tx.AppendEvent(ctx, newEvent(ctx, s.now(), eventType, string(id), data))
}

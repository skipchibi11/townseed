package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"uuid"

	"github.com/townseed/townseed/services/building/internal/domain"
)

// 住宅のIDを建築費の確保のIDに、家賃の支払いのIDを家賃の確保のIDに使う。

type ownerData struct {
	Kind     string          `json:"kind"`
	PlayerID domain.PlayerID `json:"playerId,omitempty"`
}

type holdRequestedData struct {
	HoldID  string          `json:"holdId"`
	PayerID domain.PlayerID `json:"payerId,omitempty"`
	Payer   *ownerData      `json:"payer,omitempty"` // 住民が支払うときだけ、PayerIDの代わりに使う
	Payee   ownerData       `json:"payee"`
	Amount  domain.Money    `json:"amount"`
	Purpose string          `json:"purpose"`
}

type holdData struct {
	HoldID string `json:"holdId"`
}

type holdRejectedData struct {
	HoldID string `json:"holdId"`
	Reason string `json:"reason"`
}

type rentRequestedData struct {
	RentID     domain.RentID `json:"rentId"`
	Date       int64         `json:"date"`
	Population int64         `json:"population"`
}

type rentCompletedData struct {
	RentID domain.RentID `json:"rentId"`
	Paid   domain.Money  `json:"paid"`
}

// HandleEvent は、区画と参考地価の変更、家賃の依頼、代金の結果を処理する。関係のない種類は無視する。
func (s *Service) HandleEvent(ctx context.Context, event InboundEvent) error {
	switch event.Type {
	case "land.parcel_owner_changed.v1":
		return handle(ctx, s, event, func(tx Tx, data parcelOwnerChangedData) error { return s.changeOwner(ctx, tx, data) })
	case "land.transfer_requested.v1":
		return handle(ctx, s, event, func(tx Tx, data transferData) error { return s.holdParcel(ctx, tx, data) })
	case "land.transfer_cancelled.v1":
		return handle(ctx, s, event, func(tx Tx, data transferData) error { return s.releaseParcel(ctx, tx, data) })
	case "land.reference_prices_updated.v1":
		return handle(ctx, s, event, func(tx Tx, data referencePricesUpdatedData) error { return s.saveReferencePrices(ctx, tx, data) })
	case "building.rent_requested.v1":
		return handle(ctx, s, event, func(tx Tx, data rentRequestedData) error { return s.collectRent(ctx, tx, data) })
	case "wallet.hold_placed.v1":
		return handle(ctx, s, event, func(tx Tx, data holdData) error {
			now := s.calendar.At(s.now())
			return s.fundsDecided(ctx, tx, data.HoldID,
				func(h *domain.House) (bool, error) { return h.FundsHeld(now, s.calendar) }, (*domain.Payment).FundsHeld)
		})
	case "wallet.hold_rejected.v1":
		return handle(ctx, s, event, func(tx Tx, data holdRejectedData) error {
			return s.fundsDecided(ctx, tx, data.HoldID,
				func(h *domain.House) (bool, error) { return h.Cancel(data.Reason) }, (*domain.Payment).Reject)
		})
	case "wallet.hold_settled.v1":
		return handle(ctx, s, event, func(tx Tx, data holdData) error {
			return s.fundsDecided(ctx, tx, data.HoldID, (*domain.House).Pay, (*domain.Payment).Settle)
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

// fundsDecided は、代金の結果を住宅か家賃に反映する。結果はすべての依頼元に届くため、知らないIDは無視する。
func (s *Service) fundsDecided(ctx context.Context, tx Tx, id string, house func(*domain.House) (bool, error), payment func(*domain.Payment) (bool, error)) error {
	err := s.updateHouse(ctx, tx, domain.HouseID(id), house)
	if !errors.Is(err, domain.ErrHouseNotFound) {
		return err
	}
	if err = s.updatePayment(ctx, tx, domain.PaymentID(id), payment); errors.Is(err, ErrPaymentNotFound) {
		return nil
	}
	return err
}

func (s *Service) updateHouse(ctx context.Context, tx Tx, id domain.HouseID, change func(*domain.House) (bool, error)) error {
	house, err := tx.LockHouse(ctx, id)
	if err != nil {
		return err
	}
	before := house.Status
	changed, err := change(&house)
	if err != nil {
		return fmt.Errorf("house %s is %s: %w", id, house.Status, err)
	}
	if !changed {
		return nil
	}
	if err := tx.SaveHouse(ctx, house); err != nil || before == house.Status || house.Status != domain.HouseBuilding {
		return err
	}
	// 建築が始まった
	if err := tx.SaveHouseRequest(ctx, id, s.now()); err != nil {
		return err
	}
	if err := s.requestForHouse(ctx, tx, house); err != nil {
		return err
	}
	return s.announceHouse(ctx, tx, id)
}

// announceHouse は、住宅の様子を知らせる。住宅をロックした後に呼ぶ。
func (s *Service) announceHouse(ctx context.Context, tx Tx, id domain.HouseID) error {
	view, err := tx.RefreshHouseView(ctx, id)
	if err != nil {
		return err
	}
	return s.request(ctx, tx, "building.house_updated.v1", string(id), view)
}

// requestForHouse は、建築費の確保か支払いをWalletに依頼する。
func (s *Service) requestForHouse(ctx context.Context, tx Tx, h domain.House) error {
	id := string(h.ID)
	if h.Status == domain.HousePending {
		return s.request(ctx, tx, "wallet.hold_requested.v1", id,
			holdRequestedData{HoldID: id, PayerID: h.Owner, Payee: ownerData{Kind: "operator"}, Amount: h.Price, Purpose: "house_construction"})
	}
	return s.request(ctx, tx, "wallet.settlement_requested.v1", id, holdData{id})
}

// collectRent は、その日に人が住む家を決め、家ごとの家賃の支払いを始める。
// 同じ依頼が再び届いたら、結果が出ていれば同じ答えをもう一度送る。
func (s *Service) collectRent(ctx context.Context, tx Tx, data rentRequestedData) error {
	if data.RentID == "" || data.Date < 0 || data.Population < 0 {
		return errors.New("rent request is invalid")
	}
	rent := domain.Rent{ID: data.RentID, Date: data.Date, Population: data.Population}
	added, err := tx.AddRent(ctx, rent)
	if err != nil {
		return err
	}
	if !added {
		if paid, closed, err := tx.FindPaidRent(ctx, rent.ID); err != nil || !closed {
			return err
		} else {
			return s.answerRent(ctx, tx, rent.ID, paid)
		}
	}
	houses, err := tx.ListOccupied(ctx, rent)
	if err != nil {
		return err
	}
	for _, house := range houses {
		payment := domain.Payment{ID: domain.PaymentID(uuid.NewV7().String()), Rent: rent.ID, House: house.ID, Payee: house.Owner,
			Amount: domain.DailyRent, Status: domain.PaymentPending}
		if err := tx.AddPayment(ctx, payment, rent.Date, s.now()); err != nil {
			return err
		}
		if err := s.requestForPayment(ctx, tx, payment); err != nil {
			return err
		}
	}
	return s.closeRent(ctx, tx, rent.ID)
}

func (s *Service) updatePayment(ctx context.Context, tx Tx, id domain.PaymentID, change func(*domain.Payment) (bool, error)) error {
	payment, err := tx.LockPayment(ctx, id)
	if err != nil {
		return err
	}
	changed, err := change(&payment)
	if err != nil {
		return fmt.Errorf("rent payment %s is %s: %w", id, payment.Status, err)
	}
	if !changed {
		return nil
	}
	if err := s.saveAndRequestPayment(ctx, tx, payment); err != nil {
		return err
	}
	return s.closeRent(ctx, tx, payment.Rent)
}

func (s *Service) saveAndRequestPayment(ctx context.Context, tx Tx, payment domain.Payment) error {
	if err := tx.SavePayment(ctx, payment, s.now()); err != nil {
		return err
	}
	return s.requestForPayment(ctx, tx, payment)
}

// requestForPayment は、家賃の状態に応じた依頼をWalletに送る。依頼することがなければ何もしない。
func (s *Service) requestForPayment(ctx context.Context, tx Tx, p domain.Payment) error {
	id := string(p.ID)
	switch p.Status {
	case domain.PaymentPending:
		return s.request(ctx, tx, "wallet.hold_requested.v1", id,
			holdRequestedData{HoldID: id, Payer: &ownerData{Kind: "residents"}, Payee: ownerData{"player", p.Payee}, Amount: p.Amount, Purpose: "house_rent"})
	case domain.PaymentPaying:
		return s.request(ctx, tx, "wallet.settlement_requested.v1", id, holdData{id})
	}
	return nil
}

// closeRent は、すべての家で払えるかが決まったら、合計をPopulationに答える。
func (s *Service) closeRent(ctx context.Context, tx Tx, id domain.RentID) error {
	paid, closed, err := tx.CloseRent(ctx, id)
	if err != nil || !closed {
		return err
	}
	return s.answerRent(ctx, tx, id, paid)
}

func (s *Service) answerRent(ctx context.Context, tx Tx, id domain.RentID, paid domain.Money) error {
	return s.request(ctx, tx, "building.rent_completed.v1", string(id), rentCompletedData{id, paid})
}

func (s *Service) request(ctx context.Context, tx Tx, eventType, aggregateID string, data any) error {
	return tx.AppendEvent(ctx, newEvent(ctx, s.now(), eventType, aggregateID, data))
}

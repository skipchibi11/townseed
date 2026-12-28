package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/townseed/townseed/services/shop/internal/domain"
)

// 店舗のIDを代金の確保のIDに、陳列のIDを引当のIDに、販売のIDを出庫と支払いのIDに使う。

type parcelOwnerChangedData struct {
	ParcelID domain.ParcelID `json:"parcelId"`
	OwnerID  domain.PlayerID `json:"ownerId"`
	Use      string          `json:"use"`
	Version  int64           `json:"version"`
}

type payeeData struct {
	Kind string `json:"kind"`
}

type holdRequestedData struct {
	HoldID  domain.ShopID   `json:"holdId"`
	PayerID domain.PlayerID `json:"payerId"`
	Payee   payeeData       `json:"payee"`
	Amount  domain.Money    `json:"amount"`
	Purpose string          `json:"purpose"`
}

type holdData struct {
	HoldID domain.ShopID `json:"holdId"`
}

type holdRejectedData struct {
	HoldID domain.ShopID `json:"holdId"`
	Reason string        `json:"reason"`
}

type reservationRequestedData struct {
	ReservationID domain.DisplayID `json:"reservationId"`
	OwnerID       domain.PlayerID  `json:"ownerId"`
	Item          domain.ItemID    `json:"item"`
	Quantity      int64            `json:"quantity"`
}

type reservationData struct {
	ReservationID domain.DisplayID `json:"reservationId"`
}

type reservationRejectedData struct {
	ReservationID domain.DisplayID `json:"reservationId"`
	Reason        string           `json:"reason"`
}

type reservedIssueRequestedData struct {
	IssueID       domain.SaleID    `json:"issueId"`
	ReservationID domain.DisplayID `json:"reservationId"`
	Quantity      int64            `json:"quantity"`
}

type reservedIssueData struct {
	IssueID       domain.SaleID    `json:"issueId"`
	ReservationID domain.DisplayID `json:"reservationId"`
}

type payoutRequestedData struct {
	PayoutID domain.SaleID   `json:"payoutId"`
	PayeeID  domain.PlayerID `json:"payeeId"`
	Amount   domain.Money    `json:"amount"`
	Purpose  string          `json:"purpose"`
}

type payoutData struct {
	PayoutID domain.SaleID `json:"payoutId"`
}

// HandleEvent は、区画の所有者の変更と、依頼の結果を処理する。関係のない種類は無視する。
func (s *Service) HandleEvent(ctx context.Context, event InboundEvent) error {
	switch event.Type {
	case "land.parcel_owner_changed.v1":
		return handle(ctx, s, event, func(tx Tx, data parcelOwnerChangedData) error {
			if data.OwnerID == "" {
				return errors.New("ownerId is empty")
			}
			return tx.SaveParcel(ctx, domain.Parcel{ID: data.ParcelID, Owner: data.OwnerID, Business: data.Use == "business"}, data.Version)
		})
	case "wallet.hold_placed.v1":
		return handle(ctx, s, event, func(tx Tx, data holdData) error {
			return s.updateShop(ctx, tx, data.HoldID, (*domain.Shop).FundsHeld)
		})
	case "wallet.hold_rejected.v1":
		return handle(ctx, s, event, func(tx Tx, data holdRejectedData) error {
			return s.updateShop(ctx, tx, data.HoldID, func(shop *domain.Shop) (bool, error) { return shop.Cancel(data.Reason) })
		})
	case "wallet.hold_settled.v1":
		return handle(ctx, s, event, func(tx Tx, data holdData) error {
			return s.updateShop(ctx, tx, data.HoldID, (*domain.Shop).Paid)
		})
	case "inventory.reservation_placed.v1":
		return handle(ctx, s, event, func(tx Tx, data reservationData) error {
			return s.updateDisplay(ctx, tx, data.ReservationID, func(d *domain.Display) (bool, error) { return d.Open(s.today()) })
		})
	case "inventory.reservation_rejected.v1":
		return handle(ctx, s, event, func(tx Tx, data reservationRejectedData) error {
			return s.updateDisplay(ctx, tx, data.ReservationID, func(d *domain.Display) (bool, error) { return d.Reject(data.Reason) })
		})
	case "inventory.reservation_released.v1":
		return handle(ctx, s, event, func(tx Tx, data reservationData) error {
			return s.updateDisplay(ctx, tx, data.ReservationID, (*domain.Display).Released)
		})
	case "inventory.reserved_issue_completed.v1":
		return handle(ctx, s, event, func(tx Tx, data reservedIssueData) error {
			return s.goodsIssued(ctx, tx, data)
		})
	case "wallet.payout_completed.v1":
		return handle(ctx, s, event, func(tx Tx, data payoutData) error {
			_, err := s.updateSale(ctx, tx, data.PayoutID, (*domain.Sale).Paid)
			return err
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

// updateShop は店舗の設置を進める。結果はすべての依頼元に届くため、知らないIDは無視する。
func (s *Service) updateShop(ctx context.Context, tx Tx, id domain.ShopID, change func(*domain.Shop) (bool, error)) error {
	shop, err := tx.LockShop(ctx, id)
	if errors.Is(err, domain.ErrShopNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	changed, err := change(&shop)
	if err != nil {
		return fmt.Errorf("shop %s is %s: %w", id, shop.Status, err)
	}
	if !changed {
		return nil
	}
	if err := s.saveAndRequestShop(ctx, tx, shop); err != nil || shop.Status != domain.ShopPaying {
		return err
	}
	return s.announceShop(ctx, tx, id) // 使えるようになった
}

// announceShop は、全員の地図に見せる店舗の様子を知らせる。
func (s *Service) announceShop(ctx context.Context, tx Tx, id domain.ShopID) error {
	return s.announceShops(ctx, tx, map[domain.ShopID]int64{id: 0})
}

// announceShops は、増えた買い物の回数とともに、店舗の様子を知らせる。
// 陳列、店舗の順にロックするため、トランザクションの最後に呼ぶ。店舗どうしは、待ち合わないようにIDの順にロックする。
func (s *Service) announceShops(ctx context.Context, tx Tx, visits map[domain.ShopID]int64) error {
	for _, id := range slices.Sorted(maps.Keys(visits)) {
		view, err := tx.RefreshShopView(ctx, id, visits[id])
		if err != nil {
			return err
		}
		if err := s.request(ctx, tx, "shop.shop_updated.v1", string(id), view); err != nil {
			return err
		}
	}
	return nil
}

// updateDisplay は陳列を進める。結果はすべての依頼元に届くため、知らないIDは無視する。
func (s *Service) updateDisplay(ctx context.Context, tx Tx, id domain.DisplayID, change func(*domain.Display) (bool, error)) error {
	display, err := tx.LockDisplay(ctx, id)
	if errors.Is(err, domain.ErrDisplayNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	changed, err := change(&display)
	if err != nil {
		return fmt.Errorf("display %s is %s: %w", id, display.Status, err)
	}
	if !changed {
		return nil
	}
	if err := s.saveAndRequestDisplay(ctx, tx, display); err != nil || display.Status == domain.DisplayRejected {
		return err
	}
	return s.announceShop(ctx, tx, display.Shop)
}

// updateSale は販売を進め、進んだかどうかを返す。結果はすべての依頼元に届くため、知らないIDは無視する。
func (s *Service) updateSale(ctx context.Context, tx Tx, id domain.SaleID, change func(*domain.Sale) (bool, error)) (bool, error) {
	sale, err := tx.LockSale(ctx, id)
	if errors.Is(err, domain.ErrSaleNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	changed, err := change(&sale)
	if err != nil {
		return false, fmt.Errorf("sale %s is %s: %w", id, sale.Status, err)
	}
	if !changed {
		return false, nil
	}
	return true, s.saveAndRequestSale(ctx, tx, sale)
}

// goodsIssued は、商品を出庫できた販売の代金を依頼し、これで終わる陳列があれば終える。
func (s *Service) goodsIssued(ctx context.Context, tx Tx, data reservedIssueData) error {
	display, err := tx.LockDisplay(ctx, data.ReservationID)
	if errors.Is(err, domain.ErrDisplayNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if changed, err := s.updateSale(ctx, tx, data.IssueID, (*domain.Sale).Issued); err != nil || !changed {
		return err
	}
	issuing, err := tx.HasIssuingSale(ctx, display.ID)
	if err != nil {
		return err
	}
	closed := display.CloseIfSoldOut(issuing)
	if !closed && display.Status != domain.DisplayWithdrawing {
		return nil
	}
	if err := s.saveAndRequestDisplay(ctx, tx, display); err != nil || !closed {
		return err
	}
	return s.announceShop(ctx, tx, display.Shop)
}

func (s *Service) saveAndRequestShop(ctx context.Context, tx Tx, shop domain.Shop) error {
	if err := tx.SaveShop(ctx, shop, s.now()); err != nil {
		return err
	}
	return s.requestForShop(ctx, tx, shop)
}

func (s *Service) saveAndRequestDisplay(ctx context.Context, tx Tx, display domain.Display) error {
	if err := tx.SaveDisplay(ctx, display, s.now()); err != nil {
		return err
	}
	return s.requestForDisplay(ctx, tx, display)
}

func (s *Service) saveAndRequestSale(ctx context.Context, tx Tx, sale domain.Sale) error {
	if err := tx.SaveSale(ctx, sale, s.now()); err != nil {
		return err
	}
	return s.requestForSale(ctx, tx, sale)
}

// requestForShop は、設置の状態に応じた依頼をWalletに送る。依頼することがなければ何もしない。
func (s *Service) requestForShop(ctx context.Context, tx Tx, shop domain.Shop) error {
	switch shop.Status {
	case domain.ShopPending:
		return s.request(ctx, tx, "wallet.hold_requested.v1", string(shop.ID),
			holdRequestedData{shop.ID, shop.Owner, payeeData{"operator"}, shop.Price, "shop_installation"})
	case domain.ShopPaying:
		return s.request(ctx, tx, "wallet.settlement_requested.v1", string(shop.ID), holdData{shop.ID})
	}
	return nil
}

// requestForDisplay は、陳列の状態に応じた依頼をInventoryに送る。依頼することがなければ何もしない。
func (s *Service) requestForDisplay(ctx context.Context, tx Tx, d domain.Display) error {
	switch d.Status {
	case domain.DisplayReserving:
		return s.request(ctx, tx, "inventory.reservation_requested.v1", string(d.ID),
			reservationRequestedData{d.ID, d.Player, d.Item, d.Quantity})
	case domain.DisplayWithdrawing:
		// 出庫待ちの販売の分まで解除しないよう、すべて終わってから依頼する
		if issuing, err := tx.HasIssuingSale(ctx, d.ID); err != nil || issuing {
			return err
		}
		return s.request(ctx, tx, "inventory.release_requested.v1", string(d.ID), reservationData{d.ID})
	}
	return nil
}

// requestForSale は、販売の状態に応じて、Inventoryに出庫を、Walletに支払いを依頼する。
func (s *Service) requestForSale(ctx context.Context, tx Tx, sale domain.Sale) error {
	switch sale.Status {
	case domain.SaleIssuing:
		return s.request(ctx, tx, "inventory.reserved_issue_requested.v1", string(sale.Display),
			reservedIssueRequestedData{sale.ID, sale.Display, sale.Quantity})
	case domain.SalePaying:
		return s.request(ctx, tx, "wallet.payout_requested.v1", string(sale.ID),
			payoutRequestedData{sale.ID, sale.Player, sale.Total, "shop_sale"})
	}
	return nil
}

func (s *Service) request(ctx context.Context, tx Tx, eventType, aggregateID string, data any) error {
	return tx.AppendEvent(ctx, newEvent(ctx, s.now(), eventType, aggregateID, data))
}

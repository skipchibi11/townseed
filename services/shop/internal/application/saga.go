package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"uuid"

	"github.com/townseed/townseed/services/shop/internal/domain"
)

// 店舗のIDを代金の確保のIDに、陳列のIDを引当のIDに、販売のIDを、住民の代金の確保と出庫のIDに使う。

type payerData struct {
	Kind string `json:"kind"`
}

type payeeData struct {
	Kind     string          `json:"kind"`
	PlayerID domain.PlayerID `json:"playerId,omitempty"`
}

// holdRequestedData の支払う側は、プレイヤーならPayerID、住民ならPayerで表す。
type holdRequestedData struct {
	HoldID  string          `json:"holdId"`
	PayerID domain.PlayerID `json:"payerId,omitempty"`
	Payer   *payerData      `json:"payer,omitempty"`
	Payee   payeeData       `json:"payee"`
	Amount  domain.Money    `json:"amount"`
	Tax     domain.Money    `json:"tax,omitempty"`
	Purpose string          `json:"purpose"`
}

type holdData struct {
	HoldID string `json:"holdId"`
}

type holdRejectedData struct {
	HoldID string `json:"holdId"`
	Reason string `json:"reason"`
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

type purchaseItem struct {
	Item     domain.ItemID `json:"item"`
	Quantity int64         `json:"quantity"`
}

type purchaseRequestedData struct {
	PurchaseID domain.PurchaseID `json:"purchaseId"`
	Items      []purchaseItem    `json:"items"`
}

type purchaseCompletedData struct {
	PurchaseID domain.PurchaseID `json:"purchaseId"`
	Bought     int64             `json:"bought"`
}

// HandleEvent は、区画の所有者の変更、住民の買い物の依頼、送った依頼の結果を処理する。関係のない種類は無視する。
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
	case "wallet.hold_placed.v1":
		return handle(ctx, s, event, func(tx Tx, data holdData) error {
			if err := s.updateShop(ctx, tx, domain.ShopID(data.HoldID), (*domain.Shop).FundsHeld); err != nil {
				return err
			}
			return s.decideSale(ctx, tx, domain.SaleID(data.HoldID), (*domain.Sale).FundsHeld)
		})
	case "wallet.hold_rejected.v1":
		return handle(ctx, s, event, func(tx Tx, data holdRejectedData) error {
			if err := s.updateShop(ctx, tx, domain.ShopID(data.HoldID), func(shop *domain.Shop) (bool, error) { return shop.Cancel(data.Reason) }); err != nil {
				return err
			}
			return s.decideSale(ctx, tx, domain.SaleID(data.HoldID), (*domain.Sale).Cancel)
		})
	case "wallet.hold_settled.v1":
		return handle(ctx, s, event, func(tx Tx, data holdData) error {
			if err := s.updateShop(ctx, tx, domain.ShopID(data.HoldID), (*domain.Shop).Paid); err != nil {
				return err
			}
			_, _, err := s.updateSale(ctx, tx, domain.SaleID(data.HoldID), (*domain.Sale).Paid)
			return err
		})
	case "inventory.reservation_placed.v1":
		return handle(ctx, s, event, func(tx Tx, data reservationData) error {
			return s.updateDisplay(ctx, tx, data.ReservationID, (*domain.Display).Open)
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
	case "shop.purchase_requested.v1":
		return handle(ctx, s, event, func(tx Tx, data purchaseRequestedData) error { return s.purchase(ctx, tx, data) })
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
	return s.announceShop(ctx, tx, id, 0) // 使えるようになった
}

// announceShop は、増えた買い物の回数とともに、全員の地図に見せる店舗の様子を知らせる。
// 店舗は最後にロックするため、トランザクションの最後に呼ぶ。
func (s *Service) announceShop(ctx context.Context, tx Tx, id domain.ShopID, visits int64) error {
	view, err := tx.RefreshShopView(ctx, id, visits)
	if err != nil {
		return err
	}
	return s.request(ctx, tx, "shop.shop_updated.v1", string(id), view)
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
	return s.announceShop(ctx, tx, display.Shop, 0)
}

// purchase は、街全体で安い棚から順に、同じ価格なら参考地価の高い区画の店舗から、住民が欲しい数だけ売り始める。棚の商品が足りない分は売れない。
// 同じ買い物が再び届いたら、結果が出ていれば同じ答えをもう一度送る。
func (s *Service) purchase(ctx context.Context, tx Tx, data purchaseRequestedData) error {
	if len(data.Items) == 0 || slices.ContainsFunc(data.Items, func(i purchaseItem) bool { return i.Quantity < 1 }) {
		return fmt.Errorf("purchase %s has invalid items", data.PurchaseID)
	}
	added, err := tx.AddPurchase(ctx, data.PurchaseID)
	if err != nil {
		return err
	}
	if added {
		for _, wanted := range data.Items {
			if err := s.sell(ctx, tx, data.PurchaseID, wanted); err != nil {
				return err
			}
		}
	}
	return s.answerPurchase(ctx, tx, data.PurchaseID)
}

func (s *Service) sell(ctx context.Context, tx Tx, purchase domain.PurchaseID, wanted purchaseItem) error {
	// どの陳列にも1個以上あるため、欲しい数より多くの陳列は要らない
	displays, err := tx.LockCheapestDisplays(ctx, wanted.Item, wanted.Quantity)
	if err != nil {
		return err
	}
	for _, display := range displays {
		if wanted.Quantity == 0 {
			break
		}
		sale, err := display.Sell(domain.SaleID(uuid.NewV7().String()), purchase, wanted.Quantity, s.today())
		if err != nil {
			return err
		}
		wanted.Quantity -= sale.Quantity
		if err := tx.SaveDisplay(ctx, display, s.now()); err != nil {
			return err
		}
		if err := tx.AddSale(ctx, sale, s.now()); err != nil {
			return err
		}
		if err := s.requestForSale(ctx, tx, sale); err != nil {
			return err
		}
	}
	return nil
}

// answerPurchase は、すべての販売で代金を確保できたかがわかっていれば、買えた数を知らせる。
func (s *Service) answerPurchase(ctx context.Context, tx Tx, id domain.PurchaseID) error {
	bought, decided, err := tx.DecidePurchase(ctx, id)
	if err != nil || !decided {
		return err
	}
	return s.request(ctx, tx, "shop.purchase_completed.v1", string(id), purchaseCompletedData{id, bought})
}

// decideSale は、住民の代金の確保の結果を販売に反映する。確保できなければ、商品を棚に戻す。
func (s *Service) decideSale(ctx context.Context, tx Tx, id domain.SaleID, change func(*domain.Sale) (bool, error)) error {
	display, err := tx.LockDisplayOfSale(ctx, id)
	if errors.Is(err, domain.ErrDisplayNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	sale, changed, err := s.updateSale(ctx, tx, id, change)
	if err != nil || !changed {
		return err
	}
	if sale.Status == domain.SaleCancelled {
		if err := display.Restock(sale.Quantity); err != nil {
			return fmt.Errorf("display %s is %s: %w", display.ID, display.Status, err)
		}
		if err := s.saveAndRequestDisplay(ctx, tx, display); err != nil {
			return err
		}
		return s.answerPurchase(ctx, tx, sale.Purchase)
	}
	if err := s.answerPurchase(ctx, tx, sale.Purchase); err != nil {
		return err
	}
	return s.announceShop(ctx, tx, display.Shop, 1)
}

// updateSale は販売を進め、進んだかどうかとともに返す。結果はすべての依頼元に届くため、知らないIDは無視する。
func (s *Service) updateSale(ctx context.Context, tx Tx, id domain.SaleID, change func(*domain.Sale) (bool, error)) (domain.Sale, bool, error) {
	sale, err := tx.LockSale(ctx, id)
	if errors.Is(err, domain.ErrSaleNotFound) {
		return sale, false, nil
	}
	if err != nil {
		return sale, false, err
	}
	changed, err := change(&sale)
	if err != nil {
		return sale, false, fmt.Errorf("sale %s is %s: %w", id, sale.Status, err)
	}
	if !changed {
		return sale, false, nil
	}
	return sale, true, s.saveAndRequestSale(ctx, tx, sale)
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
	if _, changed, err := s.updateSale(ctx, tx, data.IssueID, (*domain.Sale).Issued); err != nil || !changed {
		return err
	}
	pending, err := tx.HasPendingSale(ctx, display.ID)
	if err != nil {
		return err
	}
	closed := display.CloseIfSoldOut(pending)
	if !closed && display.Status != domain.DisplayWithdrawing {
		return nil
	}
	if err := s.saveAndRequestDisplay(ctx, tx, display); err != nil || !closed {
		return err
	}
	return s.announceShop(ctx, tx, display.Shop, 0)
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
			holdRequestedData{HoldID: string(shop.ID), PayerID: shop.Owner, Payee: payeeData{Kind: "operator"}, Amount: shop.Price, Purpose: "shop_installation"})
	case domain.ShopPaying:
		return s.request(ctx, tx, "wallet.settlement_requested.v1", string(shop.ID), holdData{string(shop.ID)})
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
		// 途中の販売の分まで解除しないよう、すべて終わってから依頼する
		if pending, err := tx.HasPendingSale(ctx, d.ID); err != nil || pending {
			return err
		}
		return s.request(ctx, tx, "inventory.release_requested.v1", string(d.ID), reservationData{d.ID})
	}
	return nil
}

// requestForSale は、販売の状態に応じて、Walletに代金の確保と支払いを、Inventoryに出庫を依頼する。
func (s *Service) requestForSale(ctx context.Context, tx Tx, sale domain.Sale) error {
	switch sale.Status {
	case domain.SaleHolding:
		return s.request(ctx, tx, "wallet.hold_requested.v1", string(sale.ID),
			holdRequestedData{HoldID: string(sale.ID), Payer: &payerData{"residents"}, Payee: payeeData{"player", sale.Player}, Amount: sale.Total, Tax: sale.Tax, Purpose: "shop_sale"})
	case domain.SaleIssuing:
		return s.request(ctx, tx, "inventory.reserved_issue_requested.v1", string(sale.Display),
			reservedIssueRequestedData{sale.ID, sale.Display, sale.Quantity})
	case domain.SalePaying:
		return s.request(ctx, tx, "wallet.settlement_requested.v1", string(sale.ID), holdData{string(sale.ID)})
	}
	return nil
}

func (s *Service) request(ctx context.Context, tx Tx, eventType, aggregateID string, data any) error {
	return tx.AppendEvent(ctx, newEvent(ctx, s.now(), eventType, aggregateID, data))
}

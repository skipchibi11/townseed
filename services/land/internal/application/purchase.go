package application

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/townseed/townseed/services/land/internal/domain"
)

// ErrKeyReused は、同じIdempotency-Keyが別の内容で使われたことを表す。
var ErrKeyReused = errors.New("idempotency key was used for another request")

const (
	// StalledAfter は、依頼の結果が届かないとみなすまでの時間。
	StalledAfter = 30 * time.Second
	resendLimit  = 100
)

type payeeData struct {
	Kind     string          `json:"kind"`
	PlayerID domain.PlayerID `json:"playerId,omitempty"`
}

type holdRequestedData struct {
	HoldID  domain.PurchaseID `json:"holdId"`
	PayerID domain.PlayerID   `json:"payerId"`
	Payee   payeeData         `json:"payee"`
	Amount  domain.Money      `json:"amount"`
	Purpose string            `json:"purpose"`
}

type holdData struct {
	HoldID domain.PurchaseID `json:"holdId"`
}

type holdRejectedData struct {
	HoldID domain.PurchaseID `json:"holdId"`
	Reason string            `json:"reason"`
}

type payoutRequestedData struct {
	PayoutID domain.PurchaseID `json:"payoutId"`
	PayeeID  domain.PlayerID   `json:"payeeId"`
	Amount   domain.Money      `json:"amount"`
	Purpose  string            `json:"purpose"`
}

type payoutData struct {
	PayoutID domain.PurchaseID `json:"payoutId"`
}

type transferData struct {
	PurchaseID domain.PurchaseID `json:"purchaseId"`
	ParcelID   domain.ParcelID   `json:"parcelId"`
	Version    int64             `json:"version"`
}

type transferCheckedData struct {
	PurchaseID domain.PurchaseID `json:"purchaseId"`
	ParcelID   domain.ParcelID   `json:"parcelId"`
	InUse      bool              `json:"inUse"`
}

// PurchaseRequest は、区画の購入の申し込み。運営が販売する区画ではUseを、売り出し中の区画ではPriceを使う。
type PurchaseRequest struct {
	Use   domain.LandUse
	Price domain.Money
}

// PurchaseParcel は区画の購入を受け付ける。所有者は、Walletが代金を確保した後に変わる。
// 同じキーでの再送には、最初に受け付けた購入を返す。
func (s *Service) PurchaseParcel(ctx context.Context, buyer domain.PlayerID, parcelID domain.ParcelID, request PurchaseRequest, key string) (domain.ParcelPurchase, error) {
	return s.startPurchase(ctx, buyer, parcelID, key,
		func(p domain.ParcelPurchase) bool {
			if p.Seller == "" {
				return p.Buyer == buyer && p.Use == request.Use
			}
			return p.Buyer == buyer && p.Price == request.Price
		},
		func(parcel *domain.Parcel, id domain.PurchaseID) (domain.ParcelPurchase, error) {
			if parcel.Owner == "" {
				return parcel.StartPurchase(id, buyer, request.Use)
			}
			return parcel.StartResale(id, buyer, request.Price)
		})
}

// SellToOperator は、運営による買い取りを受け付ける。使用中でなければ所有者がいなくなり、代金が支払われる。
// 同じキーでの再送には、最初に受け付けた買い取りを返す。
func (s *Service) SellToOperator(ctx context.Context, seller domain.PlayerID, parcelID domain.ParcelID, key string) (domain.ParcelPurchase, error) {
	return s.startPurchase(ctx, seller, parcelID, key,
		func(p domain.ParcelPurchase) bool { return p.Buyer == "" },
		func(parcel *domain.Parcel, id domain.PurchaseID) (domain.ParcelPurchase, error) {
			return parcel.StartBuyback(id, seller)
		})
}

// startPurchase は、区画をロックして購入を始める。sameは、キーを使った購入が同じ申し込みかを返す。
func (s *Service) startPurchase(ctx context.Context, requester domain.PlayerID, parcelID domain.ParcelID, key string,
	same func(domain.ParcelPurchase) bool, start func(*domain.Parcel, domain.PurchaseID) (domain.ParcelPurchase, error),
) (purchase domain.ParcelPurchase, err error) {
	err = s.store.InTx(ctx, func(tx Tx) error {
		parcel, err := tx.LockParcel(ctx, parcelID)
		if err != nil {
			return err
		}
		existing, found, err := tx.FindPurchaseByKey(ctx, requester, key)
		if err != nil {
			return err
		}
		if found {
			if existing.Parcel != parcelID || !same(existing) {
				return ErrKeyReused
			}
			purchase = existing
			return nil
		}
		if purchase, err = start(&parcel, domain.PurchaseID(uuid.NewV7().String())); err != nil {
			return err
		}
		if purchase.Buyer != "" {
			holdings, err := tx.CountHoldings(ctx, purchase.Buyer)
			if err != nil {
				return err
			}
			if err := domain.CheckHoldings(holdings + 1); err != nil {
				return err
			}
		}
		if err := tx.SaveParcel(ctx, parcel); err != nil {
			return err
		}
		if err := tx.AddPurchase(ctx, purchase, key, s.now()); err != nil {
			return err
		}
		return s.requestNext(ctx, tx, purchase)
	})
	return purchase, err
}

// OfferParcel は、自分の区画に価格を付けて売り出す。
func (s *Service) OfferParcel(ctx context.Context, player domain.PlayerID, id domain.ParcelID, price domain.Money) (domain.Parcel, error) {
	return s.updateParcel(ctx, id, func(p *domain.Parcel) error { return p.Offer(player, price) })
}

// WithdrawParcel は、自分の区画の売り出しを取り下げる。
func (s *Service) WithdrawParcel(ctx context.Context, player domain.PlayerID, id domain.ParcelID) (domain.Parcel, error) {
	return s.updateParcel(ctx, id, func(p *domain.Parcel) error { return p.Withdraw(player) })
}

func (s *Service) updateParcel(ctx context.Context, id domain.ParcelID, change func(*domain.Parcel) error) (parcel domain.Parcel, err error) {
	err = s.store.InTx(ctx, func(tx Tx) error {
		if parcel, err = tx.LockParcel(ctx, id); err != nil {
			return err
		}
		if err := change(&parcel); err != nil {
			return err
		}
		return tx.SaveParcel(ctx, parcel)
	})
	return parcel, err
}

// GetPurchase は、自分が申し込んだ購入を返す。ほかのプレイヤーの購入は、存在しないものとして扱う。
func (s *Service) GetPurchase(ctx context.Context, player domain.PlayerID, id domain.PurchaseID) (domain.ParcelPurchase, error) {
	purchase, err := s.store.GetPurchase(ctx, id)
	if err == nil && purchase.Requester() != player {
		return domain.ParcelPurchase{}, domain.ErrPurchaseNotFound
	}
	return purchase, err
}

// ResendStalledPurchases は、結果が届かない購入の依頼を同じIDで再送し、その件数を返す。
func (s *Service) ResendStalledPurchases(ctx context.Context) (count int, err error) {
	err = s.store.InTx(ctx, func(tx Tx) error {
		purchases, err := tx.LockStalledPurchases(ctx, s.now().Add(-StalledAfter), resendLimit)
		if err != nil {
			return err
		}
		for _, purchase := range purchases {
			if err := tx.SavePurchase(ctx, purchase, s.now()); err != nil {
				return err
			}
			if err := s.requestNext(ctx, tx, purchase); err != nil {
				return err
			}
		}
		count = len(purchases)
		return nil
	})
	return count, err
}

// requestNext は、購入の状態に応じて、区画の停止、代金の確保、支払いのいずれかを依頼する。
func (s *Service) requestNext(ctx context.Context, tx Tx, p domain.ParcelPurchase) error {
	request := func(eventType, aggregateID string, data any) error {
		return tx.AppendEvent(ctx, newEvent(ctx, s.now(), eventType, aggregateID, data))
	}
	switch p.Status {
	case domain.PurchasePreparing:
		// 区画の所有者の変更と順に届くよう、区画のIDで送る
		return request("land.transfer_requested.v1", string(p.Parcel), transferData{p.ID, p.Parcel, p.Version})
	case domain.PurchasePending:
		payee, purpose := payeeData{Kind: "operator"}, "parcel_purchase"
		if p.Seller != "" {
			payee, purpose = payeeData{"player", p.Seller}, "parcel_sale"
		}
		return request("wallet.hold_requested.v1", string(p.ID), holdRequestedData{p.ID, p.Buyer, payee, p.Price, purpose})
	case domain.PurchasePaying:
		if p.Buyer == "" {
			return request("wallet.payout_requested.v1", string(p.ID), payoutRequestedData{p.ID, p.Seller, p.Price, "parcel_buyback"})
		}
		return request("wallet.settlement_requested.v1", string(p.ID), holdData{p.ID})
	}
	return fmt.Errorf("purchase %s is already %s", p.ID, p.Status)
}

// checkParcel は、使う側のサービスの答えを受け取る。全員が区画を止めたら次へ進み、使用中なら取り消す。
func (s *Service) checkParcel(ctx context.Context, tx Tx, user domain.User, data transferCheckedData) error {
	purchase, found, err := lockPurchase(ctx, tx, data.PurchaseID)
	if err != nil || !found || !purchase.Checked(user) {
		return err // 答えを待っていない相手か、再送した問い合わせへの2回目以降の答え
	}
	if data.InUse {
		return s.cancel(ctx, tx, purchase, domain.ReasonInUse)
	}
	if purchase.Status == domain.PurchasePending && purchase.Buyer == "" {
		return s.handOver(ctx, tx, purchase) // 運営は代金の確保が要らない
	}
	if err := tx.SavePurchase(ctx, purchase, s.now()); err != nil || purchase.Status != domain.PurchasePending {
		return err
	}
	return s.requestNext(ctx, tx, purchase)
}

func (s *Service) fundsHeld(ctx context.Context, tx Tx, id domain.PurchaseID) error {
	purchase, found, err := lockPurchase(ctx, tx, id)
	if err != nil || !found {
		return err
	}
	if purchase.Status == domain.PurchasePaying || purchase.Status == domain.PurchaseCompleted {
		return nil // 再送した依頼への、2回目以降の結果
	}
	return s.handOver(ctx, tx, purchase)
}

func (s *Service) handOver(ctx context.Context, tx Tx, purchase domain.ParcelPurchase) error {
	parcel, err := tx.LockParcel(ctx, purchase.Parcel)
	if err != nil {
		return err
	}
	if err := purchase.HandOver(&parcel); err != nil {
		return fmt.Errorf("purchase %s is %s: %w", purchase.ID, purchase.Status, err)
	}
	if err := tx.SaveParcel(ctx, parcel); err != nil {
		return err
	}
	if err := tx.SavePurchase(ctx, purchase, s.now()); err != nil {
		return err
	}
	if err := s.announceOwner(ctx, tx, parcel); err != nil {
		return err
	}
	return s.requestNext(ctx, tx, purchase)
}

func (s *Service) cancelPurchase(ctx context.Context, tx Tx, id domain.PurchaseID, reason string) error {
	purchase, found, err := lockPurchase(ctx, tx, id)
	if err != nil || !found || purchase.Status == domain.PurchaseCancelled {
		return err
	}
	return s.cancel(ctx, tx, purchase, reason)
}

// cancel は購入を取り消す。使う側のサービスが止めた区画は、再び使えるようにする。
func (s *Service) cancel(ctx context.Context, tx Tx, purchase domain.ParcelPurchase, reason string) error {
	if err := purchase.Cancel(reason); err != nil {
		return fmt.Errorf("purchase %s is %s: %w", purchase.ID, purchase.Status, err)
	}
	if err := tx.SavePurchase(ctx, purchase, s.now()); err != nil || purchase.Seller == "" {
		return err
	}
	parcel, err := tx.LockParcel(ctx, purchase.Parcel)
	if err != nil {
		return err
	}
	parcel.Release()
	if err := tx.SaveParcel(ctx, parcel); err != nil {
		return err
	}
	return tx.AppendEvent(ctx, newEvent(ctx, s.now(), "land.transfer_cancelled.v1", string(parcel.ID),
		transferData{purchase.ID, parcel.ID, parcel.Version}))
}

func (s *Service) completePurchase(ctx context.Context, tx Tx, id domain.PurchaseID) error {
	purchase, found, err := lockPurchase(ctx, tx, id)
	if err != nil || !found || purchase.Status == domain.PurchaseCompleted {
		return err
	}
	if err := purchase.Complete(); err != nil {
		return fmt.Errorf("purchase %s is %s: %w", id, purchase.Status, err)
	}
	return tx.SavePurchase(ctx, purchase, s.now())
}

// lockPurchase は、Landの購入でなければfalseを返す。Walletの結果は、すべての依頼元に届く。
func lockPurchase(ctx context.Context, tx Tx, id domain.PurchaseID) (domain.ParcelPurchase, bool, error) {
	purchase, err := tx.LockPurchase(ctx, id)
	if errors.Is(err, domain.ErrPurchaseNotFound) {
		return purchase, false, nil
	}
	return purchase, err == nil, err
}

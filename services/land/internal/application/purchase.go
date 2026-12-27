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
	// StalledAfter は、Walletから結果が届かないとみなすまでの時間。
	StalledAfter = 30 * time.Second
	resendLimit  = 100
)

type payeeData struct {
	Kind string `json:"kind"`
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

// PurchaseParcel は区画の購入を受け付ける。所有者は、Walletが代金を確保した後に変わる。
// 同じキーでの再送には、最初に受け付けた購入を返す。
func (s *Service) PurchaseParcel(ctx context.Context, buyer domain.PlayerID, parcelID domain.ParcelID, use domain.LandUse, key string) (purchase domain.ParcelPurchase, err error) {
	err = s.store.InTx(ctx, func(tx Tx) error {
		parcel, err := tx.LockParcel(ctx, parcelID)
		if err != nil {
			return err
		}
		existing, found, err := tx.FindPurchaseByKey(ctx, buyer, key)
		if err != nil {
			return err
		}
		if found {
			if existing.Parcel != parcelID || existing.Use != use {
				return ErrKeyReused
			}
			purchase = existing
			return nil
		}
		if purchase, err = parcel.StartPurchase(domain.PurchaseID(uuid.NewV7().String()), buyer, use); err != nil {
			return err
		}
		if err := tx.AddPurchase(ctx, purchase, key, s.now()); err != nil {
			return err
		}
		return s.requestWallet(ctx, tx, purchase)
	})
	return purchase, err
}

// GetPurchase は自分の購入を返す。ほかのプレイヤーの購入は、存在しないものとして扱う。
func (s *Service) GetPurchase(ctx context.Context, buyer domain.PlayerID, id domain.PurchaseID) (domain.ParcelPurchase, error) {
	purchase, err := s.store.GetPurchase(ctx, id)
	if err == nil && purchase.Buyer != buyer {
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
			if err := s.requestWallet(ctx, tx, purchase); err != nil {
				return err
			}
		}
		count = len(purchases)
		return nil
	})
	return count, err
}

// requestWallet は、購入の状態に応じて、代金の確保か支払いをWalletに依頼する。
func (s *Service) requestWallet(ctx context.Context, tx Tx, purchase domain.ParcelPurchase) error {
	var eventType string
	var data any
	switch purchase.Status {
	case domain.PurchasePending:
		eventType = "wallet.hold_requested.v1"
		data = holdRequestedData{purchase.ID, purchase.Buyer, payeeData{"operator"}, purchase.Price, "parcel_purchase"}
	case domain.PurchasePaying:
		eventType, data = "wallet.settlement_requested.v1", holdData{purchase.ID}
	default:
		return fmt.Errorf("purchase %s is already %s", purchase.ID, purchase.Status)
	}
	return tx.AppendEvent(ctx, newEvent(ctx, s.now(), eventType, string(purchase.ID), data))
}

func (s *Service) handOverParcel(ctx context.Context, tx Tx, id domain.PurchaseID) error {
	purchase, found, err := lockPurchase(ctx, tx, id)
	if err != nil || !found {
		return err
	}
	if purchase.Status == domain.PurchasePaying || purchase.Status == domain.PurchaseCompleted {
		return nil // 再送した依頼への、2回目以降の結果
	}
	parcel, err := tx.LockParcel(ctx, purchase.Parcel)
	if err != nil {
		return err
	}
	if err := purchase.HandOver(&parcel); err != nil {
		return fmt.Errorf("purchase %s is %s: %w", id, purchase.Status, err)
	}
	if err := tx.SaveParcelOwner(ctx, parcel); err != nil {
		return err
	}
	if err := tx.SavePurchase(ctx, purchase, s.now()); err != nil {
		return err
	}
	if err := s.announceOwner(ctx, tx, parcel); err != nil {
		return err
	}
	return s.requestWallet(ctx, tx, purchase)
}

func (s *Service) cancelPurchase(ctx context.Context, tx Tx, id domain.PurchaseID, reason string) error {
	purchase, found, err := lockPurchase(ctx, tx, id)
	if err != nil || !found || purchase.Status == domain.PurchaseCancelled {
		return err
	}
	if err := purchase.Cancel(reason); err != nil {
		return fmt.Errorf("purchase %s is %s: %w", id, purchase.Status, err)
	}
	return tx.SavePurchase(ctx, purchase, s.now())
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

package application

import (
	"context"
	"fmt"

	"github.com/townseed/townseed/services/wallet/internal/domain"
)

type payoutRequestedData struct {
	PayoutID domain.PayoutID `json:"payoutId"`
	PayeeID  domain.PlayerID `json:"payeeId"`
	Amount   domain.Money    `json:"amount"`
	Purpose  string          `json:"purpose"`
}

type payoutData struct {
	PayoutID domain.PayoutID `json:"payoutId"`
}

// payOut は運営の口座から通貨を発行する。口座がまだなければ失敗とし、再配信で処理する。
func (s *Service) payOut(ctx context.Context, tx Tx, event InboundEvent, data payoutRequestedData) error {
	payout, err := domain.NewPayout(data.PayoutID, data.PayeeID, data.Amount, data.Purpose)
	if err != nil {
		return err
	}
	// 同じ支払いの依頼は、口座のロックで1つずつ処理する
	operator, payee, err := lockPair(ctx, tx, domain.Operator, domain.PlayerOwner(payout.Payee))
	if err != nil {
		return err
	}
	existing, found, err := tx.FindPayout(ctx, payout.ID)
	if err != nil {
		return err
	}
	if found {
		if existing != payout {
			return fmt.Errorf("payout %s was requested with different terms", payout.ID)
		}
	} else {
		if err := domain.Issue(operator, payee, payout.Amount); err != nil {
			return err
		}
		if err := tx.AddPayout(ctx, payout); err != nil {
			return err
		}
		if err := s.saveTransfer(ctx, tx, operator, payee, LedgerEntry{
			Amount: payout.Amount, Reason: payout.Purpose, PayoutID: payout.ID, EventID: event.ID,
		}); err != nil {
			return err
		}
	}
	return tx.AppendEvent(ctx, newEvent(ctx, s.now(), "wallet.payout_completed.v1", string(payout.ID), payoutData{payout.ID}))
}

package application

import (
	"context"
	"fmt"

	"github.com/townseed/townseed/services/wallet/internal/domain"
)

const reasonAllowance = "residents_allowance"

type allowanceRequestedData struct {
	AllowanceID domain.AllowanceID `json:"allowanceId"`
	Amount      domain.Money       `json:"amount"`
	Limit       domain.Money       `json:"limit"`
}

type allowanceCompletedData struct {
	AllowanceID domain.AllowanceID `json:"allowanceId"`
	Issued      domain.Money       `json:"issued"`
}

// issueAllowance は、住民の口座へ、残高が上限を超えない分だけ通貨を発行する。
// 再送には、その後の残高にかかわらず、最初に発行した金額を答える。
func (s *Service) issueAllowance(ctx context.Context, tx Tx, event InboundEvent, data allowanceRequestedData) error {
	allowance, err := domain.NewAllowance(data.AllowanceID, data.Amount, data.Limit)
	if err != nil {
		return err
	}
	// 同じ発行の依頼は、口座のロックで1つずつ処理する
	operator, residents, err := lockPair(ctx, tx, domain.Operator, domain.Residents)
	if err != nil {
		return err
	}
	existing, issued, found, err := tx.FindAllowance(ctx, allowance.ID)
	if err != nil {
		return err
	}
	if found && existing != allowance {
		return fmt.Errorf("allowance %s was requested with different terms", allowance.ID)
	}
	if !found {
		issued = allowance.Issuable(*residents)
		if err := tx.AddAllowance(ctx, allowance, issued); err != nil {
			return err
		}
		if issued > 0 {
			if err := domain.Issue(operator, residents, issued); err != nil {
				return err
			}
			if err := s.saveTransfer(ctx, tx, operator, residents, LedgerEntry{
				Amount: issued, Reason: reasonAllowance, AllowanceID: allowance.ID, EventID: event.ID,
			}); err != nil {
				return err
			}
		}
	}
	return tx.AppendEvent(ctx, newEvent(ctx, s.now(), "wallet.allowance_completed.v1", string(allowance.ID),
		allowanceCompletedData{allowance.ID, issued}))
}

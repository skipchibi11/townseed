package application

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/townseed/townseed/services/inventory/internal/domain"
)

type issueLineData struct {
	Item     domain.ItemID `json:"item"`
	Quantity int64         `json:"quantity"`
}

type issueRequestedData struct {
	IssueID domain.IssueID  `json:"issueId"`
	OwnerID domain.PlayerID `json:"ownerId"`
	Lines   []issueLineData `json:"lines"`
}

type issueData struct {
	IssueID domain.IssueID `json:"issueId"`
}

type issueRejectedData struct {
	IssueID domain.IssueID      `json:"issueId"`
	Reason  domain.RejectReason `json:"reason"`
}

type receiptRequestedData struct {
	ReceiptID domain.ReceiptID `json:"receiptId"`
	OwnerID   domain.PlayerID  `json:"ownerId"`
	Item      domain.ItemID    `json:"item"`
	Quantity  int64            `json:"quantity"`
}

type receiptData struct {
	ReceiptID domain.ReceiptID `json:"receiptId"`
}

func (s *Service) issue(ctx context.Context, tx Tx, event InboundEvent, data issueRequestedData) error {
	lines := make([]domain.IssueLine, len(data.Lines))
	for i, line := range data.Lines {
		lines[i] = domain.IssueLine(line)
	}
	issue, err := domain.NewIssue(data.IssueID, data.OwnerID, lines)
	if err != nil {
		return err
	}
	existing, found, err := tx.FindIssue(ctx, issue.ID)
	if err != nil {
		return err
	}
	if found {
		// 別のイベントとして再送された依頼には、最初の結果をもう一度知らせる
		if !existing.SameRequest(issue) {
			return fmt.Errorf("issue %s was requested with different terms", issue.ID)
		}
		return s.announceIssue(ctx, tx, existing)
	}
	if slices.ContainsFunc(issue.Lines, func(l domain.IssueLine) bool { return !domain.KnownItem(l.Item) }) {
		issue.RejectReason = domain.RejectUnknownItem
	} else if err := s.takeStocks(ctx, tx, event, issue); errors.Is(err, domain.ErrInsufficientStock) {
		issue.RejectReason = domain.RejectInsufficientStock
	} else if err != nil {
		return err
	}
	if err := tx.AddIssue(ctx, issue); err != nil {
		return err
	}
	return s.announceIssue(ctx, tx, issue)
}

// takeStocks は、すべての品目がそろうと確かめてから、在庫を減らす。
func (s *Service) takeStocks(ctx context.Context, tx Tx, event InboundEvent, issue domain.Issue) error {
	// 常に品目の順でロックし、同じ品目を使う出庫どうしが待ち合わないようにする
	stocks := make([]domain.Stock, len(issue.Lines))
	for i, line := range issue.Lines {
		stock, err := tx.LockStock(ctx, issue.Owner, line.Item)
		if err != nil {
			return err
		}
		stocks[i] = stock
	}
	if err := issue.TakeFrom(stocks); err != nil {
		return err
	}
	for i, line := range issue.Lines {
		if err := tx.SaveStock(ctx, stocks[i], Movement{-line.Quantity, "issue", event.ID, s.now()}); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) announceIssue(ctx context.Context, tx Tx, issue domain.Issue) error {
	if issue.RejectReason != "" {
		return tx.AppendEvent(ctx, newEvent(ctx, s.now(), "inventory.issue_rejected.v1", string(issue.ID), issueRejectedData{issue.ID, issue.RejectReason}))
	}
	return tx.AppendEvent(ctx, newEvent(ctx, s.now(), "inventory.issue_completed.v1", string(issue.ID), issueData{issue.ID}))
}

func (s *Service) receiveRequested(ctx context.Context, tx Tx, event InboundEvent, data receiptRequestedData) error {
	receipt, err := domain.NewReceipt(data.ReceiptID, data.OwnerID, data.Item, data.Quantity)
	if err != nil {
		return err
	}
	existing, found, err := tx.FindReceipt(ctx, receipt.ID)
	if err != nil {
		return err
	}
	if found {
		if existing != receipt {
			return fmt.Errorf("receipt %s was requested with different terms", receipt.ID)
		}
	} else {
		if err := s.receive(ctx, tx, event, receipt.Owner, receipt.Item, receipt.Quantity, "receipt"); err != nil {
			return err
		}
		if err := tx.AddReceipt(ctx, receipt); err != nil {
			return err
		}
	}
	return tx.AppendEvent(ctx, newEvent(ctx, s.now(), "inventory.receipt_completed.v1", string(receipt.ID), receiptData{receipt.ID}))
}

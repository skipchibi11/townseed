package application

import (
	"context"
	"fmt"

	"github.com/townseed/townseed/services/inventory/internal/domain"
)

type reservedIssueRequestedData struct {
	IssueID       domain.IssueID       `json:"issueId"`
	ReservationID domain.ReservationID `json:"reservationId"`
	Quantity      int64                `json:"quantity"`
}

type reservedIssueData struct {
	IssueID       domain.IssueID       `json:"issueId"`
	ReservationID domain.ReservationID `json:"reservationId"`
}

// issueReserved は引当済みの在庫を減らす。残りを超える依頼は、依頼元の誤りなので失敗とする。
func (s *Service) issueReserved(ctx context.Context, tx Tx, event InboundEvent, data reservedIssueRequestedData) error {
	// 同じ引当の移転、出庫、解除は、このロックで1つずつ処理する
	reservation, err := lockReservation(ctx, tx, data.ReservationID)
	if err != nil {
		return err
	}
	issue, err := domain.NewReservedIssue(data.IssueID, reservation.ID, data.Quantity)
	if err != nil {
		return err
	}
	existing, found, err := tx.FindReservedIssue(ctx, issue.ID)
	if err != nil {
		return err
	}
	if found {
		// 別のイベントとして再送された依頼には、最初の結果をもう一度知らせる
		if existing != issue {
			return fmt.Errorf("issue %s was requested with different terms", issue.ID)
		}
	} else {
		stock, err := tx.LockStock(ctx, reservation.Owner, reservation.Item)
		if err != nil {
			return err
		}
		if err := reservation.Issue(&stock, issue.Quantity); err != nil {
			return fmt.Errorf("issue %s: %w", issue.ID, err)
		}
		if err := tx.SaveStock(ctx, stock, Movement{-issue.Quantity, "reserved_issue", event.ID, s.now()}); err != nil {
			return err
		}
		if err := tx.SaveReservation(ctx, reservation); err != nil {
			return err
		}
		if err := tx.AddReservedIssue(ctx, issue); err != nil {
			return err
		}
	}
	return s.announce(ctx, tx, "inventory.reserved_issue_completed.v1", reservation.ID, reservedIssueData{issue.ID, reservation.ID})
}

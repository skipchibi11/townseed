package persistence

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/townseed/townseed/services/inventory/internal/domain"
)

func (t transaction) FindIssue(ctx context.Context, id domain.IssueID) (domain.Issue, bool, error) {
	var issue domain.Issue
	var items []string
	var quantities []int64
	err := t.tx.QueryRow(ctx, "SELECT id::text, player_id, item_ids, quantities, reject_reason FROM issues WHERE id = $1", id).
		Scan(&issue.ID, &issue.Owner, &items, &quantities, &issue.RejectReason)
	if errors.Is(err, pgx.ErrNoRows) {
		return issue, false, nil
	}
	if err != nil {
		return issue, false, err
	}
	for i, item := range items {
		issue.Lines = append(issue.Lines, domain.IssueLine{Item: domain.ItemID(item), Quantity: quantities[i]})
	}
	return issue, true, nil
}

func (t transaction) AddIssue(ctx context.Context, issue domain.Issue) error {
	items := make([]string, len(issue.Lines))
	quantities := make([]int64, len(issue.Lines))
	for i, line := range issue.Lines {
		items[i], quantities[i] = string(line.Item), line.Quantity
	}
	_, err := t.tx.Exec(ctx, "INSERT INTO issues (id, player_id, item_ids, quantities, reject_reason) VALUES ($1, $2, $3, $4, $5)",
		issue.ID, issue.Owner, items, quantities, issue.RejectReason)
	return err
}

func (t transaction) FindReceipt(ctx context.Context, id domain.ReceiptID) (domain.Receipt, bool, error) {
	var r domain.Receipt
	err := t.tx.QueryRow(ctx, "SELECT id::text, player_id, item_id, quantity FROM receipts WHERE id = $1", id).
		Scan(&r.ID, &r.Owner, &r.Item, &r.Quantity)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, false, nil
	}
	return r, err == nil, err
}

func (t transaction) AddReceipt(ctx context.Context, r domain.Receipt) error {
	_, err := t.tx.Exec(ctx, "INSERT INTO receipts (id, player_id, item_id, quantity) VALUES ($1, $2, $3, $4)", r.ID, r.Owner, r.Item, r.Quantity)
	return err
}

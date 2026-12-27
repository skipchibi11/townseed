package persistence

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/townseed/townseed/services/inventory/internal/domain"
)

func (t transaction) LockReservation(ctx context.Context, id domain.ReservationID) (domain.Reservation, bool, error) {
	var r domain.Reservation
	err := t.tx.QueryRow(ctx, `SELECT id::text, player_id, item_id, quantity, remaining, status, reject_reason
		FROM reservations WHERE id = $1 FOR UPDATE`, id).
		Scan(&r.ID, &r.Owner, &r.Item, &r.Quantity, &r.Remaining, &r.Status, &r.RejectReason)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, false, nil
	}
	return r, err == nil, err
}

func (t transaction) AddReservation(ctx context.Context, r domain.Reservation) error {
	_, err := t.tx.Exec(ctx, `INSERT INTO reservations (id, player_id, item_id, quantity, remaining, status, reject_reason)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`, r.ID, r.Owner, r.Item, r.Quantity, r.Remaining, r.Status, r.RejectReason)
	return err
}

func (t transaction) SaveReservation(ctx context.Context, r domain.Reservation) error {
	_, err := t.tx.Exec(ctx, "UPDATE reservations SET remaining = $2, status = $3 WHERE id = $1", r.ID, r.Remaining, r.Status)
	return err
}

func (t transaction) FindTransfer(ctx context.Context, id domain.TransferID) (domain.Transfer, bool, error) {
	var f domain.Transfer
	err := t.tx.QueryRow(ctx, "SELECT id::text, reservation_id::text, recipient_id, quantity, completed FROM transfers WHERE id = $1", id).
		Scan(&f.ID, &f.Reservation, &f.Recipient, &f.Quantity, &f.Completed)
	if errors.Is(err, pgx.ErrNoRows) {
		return f, false, nil
	}
	return f, err == nil, err
}

func (t transaction) AddTransfer(ctx context.Context, f domain.Transfer) error {
	_, err := t.tx.Exec(ctx, "INSERT INTO transfers (id, reservation_id, recipient_id, quantity, completed) VALUES ($1, $2, $3, $4, $5)",
		f.ID, f.Reservation, f.Recipient, f.Quantity, f.Completed)
	return err
}

func (t transaction) FindReservedIssue(ctx context.Context, id domain.IssueID) (domain.ReservedIssue, bool, error) {
	var i domain.ReservedIssue
	err := t.tx.QueryRow(ctx, "SELECT id::text, reservation_id::text, quantity FROM reserved_issues WHERE id = $1", id).
		Scan(&i.ID, &i.Reservation, &i.Quantity)
	if errors.Is(err, pgx.ErrNoRows) {
		return i, false, nil
	}
	return i, err == nil, err
}

func (t transaction) AddReservedIssue(ctx context.Context, i domain.ReservedIssue) error {
	_, err := t.tx.Exec(ctx, "INSERT INTO reserved_issues (id, reservation_id, quantity) VALUES ($1, $2, $3)", i.ID, i.Reservation, i.Quantity)
	return err
}

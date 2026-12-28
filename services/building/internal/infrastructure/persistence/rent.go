package persistence

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/townseed/townseed/services/building/internal/application"
	"github.com/townseed/townseed/services/building/internal/domain"
)

const selectPayment = "SELECT id::text, rent_id::text, house_id::text, payee_id, amount, status FROM rent_payments "

func (t transaction) AddRent(ctx context.Context, r domain.Rent) (bool, error) {
	// 同じ日に別のIDの依頼が届いたら、一意制約で失敗させる
	tag, err := t.tx.Exec(ctx, "INSERT INTO rents (id, date, population) VALUES ($1, $2, $3) ON CONFLICT (id) DO NOTHING", r.ID, r.Date, r.Population)
	return tag.RowsAffected() == 1, err
}

func (t transaction) ListOccupied(ctx context.Context, r domain.Rent) ([]domain.House, error) {
	// 完成の処理が遅れていても、期限で判断する
	return many[domain.House](t.tx.Query(ctx, selectHouse+`LEFT JOIN reference_prices r ON r.parcel_id = h.parcel_id
		WHERE h.status IN ('building', 'completed') AND h.completes_at <= $1 AND p.owner_id <> ''
		ORDER BY coalesce(r.price, 0) DESC, h.completes_at, h.id LIMIT $2`, r.Start(), r.Occupied()))
}

func (t transaction) AddPayment(ctx context.Context, p domain.Payment, date int64, requestedAt time.Time) error {
	_, err := t.tx.Exec(ctx, `INSERT INTO rent_payments (id, rent_id, house_id, date, payee_id, amount, status, requested_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`, p.ID, p.Rent, p.House, date, p.Payee, p.Amount, p.Status, requestedAt)
	return err
}

func (t transaction) LockPayment(ctx context.Context, id domain.PaymentID) (domain.Payment, error) {
	// 同じ日の支払いの結果は1つずつ反映し、最後の1件が合計を答えられるようにする
	if _, err := t.tx.Exec(ctx, "SELECT 1 FROM rents WHERE id = (SELECT rent_id FROM rent_payments WHERE id = $1) FOR UPDATE", id); err != nil {
		return domain.Payment{}, err
	}
	return onePayment(t.tx.Query(ctx, selectPayment+"WHERE id = $1 FOR UPDATE", id))
}

func (t transaction) SavePayment(ctx context.Context, p domain.Payment, requestedAt time.Time) error {
	_, err := t.tx.Exec(ctx, "UPDATE rent_payments SET status = $2, requested_at = $3 WHERE id = $1", p.ID, p.Status, requestedAt)
	return err
}

func (t transaction) LockStalledPayments(ctx context.Context, before time.Time, limit int) ([]domain.Payment, error) {
	return many[domain.Payment](t.tx.Query(ctx, selectPayment+`WHERE status IN ('pending', 'paying') AND requested_at <= $1
		ORDER BY requested_at LIMIT $2 FOR UPDATE SKIP LOCKED`, before, limit))
}

func (t transaction) CloseRent(ctx context.Context, id domain.RentID) (paid domain.Money, closed bool, err error) {
	err = t.tx.QueryRow(ctx, `UPDATE rents SET paid = (SELECT coalesce(sum(amount), 0) FROM rent_payments WHERE rent_id = $1 AND status <> 'rejected')
		WHERE id = $1 AND paid IS NULL AND NOT EXISTS (SELECT 1 FROM rent_payments WHERE rent_id = $1 AND status = 'pending')
		RETURNING paid`, id).Scan(&paid)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, false, nil
	}
	return paid, err == nil, err
}

func (t transaction) FindPaidRent(ctx context.Context, id domain.RentID) (domain.Money, bool, error) {
	var paid *domain.Money
	if err := t.tx.QueryRow(ctx, "SELECT paid FROM rents WHERE id = $1", id).Scan(&paid); err != nil || paid == nil {
		return 0, false, err
	}
	return *paid, true, nil
}

var _ application.Tx = transaction{}

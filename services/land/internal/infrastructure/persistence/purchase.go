package persistence

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/townseed/townseed/services/land/internal/domain"
)

const selectPurchase = "SELECT id::text, parcel_id::text, buyer_id, land_use, price, status, cancel_reason FROM parcel_purchases "

// purchaseOf は1件の購入を返す。なければErrPurchaseNotFoundを返す。
func purchaseOf(rows pgx.Rows, err error) (domain.ParcelPurchase, error) {
	if err != nil {
		return domain.ParcelPurchase{}, err
	}
	purchase, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[domain.ParcelPurchase])
	if errors.Is(err, pgx.ErrNoRows) {
		err = domain.ErrPurchaseNotFound
	}
	return purchase, err
}

func (s *Store) GetPurchase(ctx context.Context, id domain.PurchaseID) (domain.ParcelPurchase, error) {
	return purchaseOf(s.pool.Query(ctx, selectPurchase+"WHERE id = $1", id))
}

func (t transaction) LockPurchase(ctx context.Context, id domain.PurchaseID) (domain.ParcelPurchase, error) {
	return purchaseOf(t.tx.Query(ctx, selectPurchase+"WHERE id = $1 FOR UPDATE", id))
}

func (t transaction) FindPurchaseByKey(ctx context.Context, buyer domain.PlayerID, key string) (domain.ParcelPurchase, bool, error) {
	purchase, err := purchaseOf(t.tx.Query(ctx, selectPurchase+"WHERE buyer_id = $1 AND idempotency_key = $2", buyer, key))
	if errors.Is(err, domain.ErrPurchaseNotFound) {
		return purchase, false, nil
	}
	return purchase, err == nil, err
}

func (t transaction) LockStalledPurchases(ctx context.Context, before time.Time, limit int) ([]domain.ParcelPurchase, error) {
	rows, err := t.tx.Query(ctx, selectPurchase+`WHERE status IN ('pending', 'paying') AND requested_at <= $1
		ORDER BY requested_at LIMIT $2 FOR UPDATE SKIP LOCKED`, before, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[domain.ParcelPurchase])
}

func (t transaction) AddPurchase(ctx context.Context, p domain.ParcelPurchase, key string, requestedAt time.Time) error {
	_, err := t.tx.Exec(ctx, `INSERT INTO parcel_purchases (id, parcel_id, buyer_id, land_use, idempotency_key, price, status, cancel_reason, requested_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`, p.ID, p.Parcel, p.Buyer, p.Use, key, p.Price, p.Status, p.CancelReason, requestedAt)
	return err
}

func (t transaction) SavePurchase(ctx context.Context, p domain.ParcelPurchase, requestedAt time.Time) error {
	_, err := t.tx.Exec(ctx, "UPDATE parcel_purchases SET status = $2, cancel_reason = $3, requested_at = $4 WHERE id = $1",
		p.ID, p.Status, p.CancelReason, requestedAt)
	return err
}

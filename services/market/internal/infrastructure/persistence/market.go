package persistence

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/townseed/townseed/services/market/internal/application"
	"github.com/townseed/townseed/services/market/internal/domain"
)

const (
	selectListing = `SELECT l.id::text, l.seller_id, l.item_id, l.unit_price, l.quantity, l.remaining, l.status, l.reject_reason
		FROM listings l `
	selectOrder = `SELECT o.id::text, o.listing_id::text, l.seller_id, l.item_id, o.buyer_id, o.quantity, o.total, o.status, o.cancel_reason
		FROM orders o JOIN listings l ON l.id = o.listing_id `
	active = "o.status NOT IN ('completed', 'cancelled')"
)

func many[T any](rows pgx.Rows, err error) ([]T, error) {
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[T])
}

// one は1行を返す。なければnotFoundを返す。
func one[T any](notFound error) func(pgx.Rows, error) (T, error) {
	return func(rows pgx.Rows, err error) (T, error) {
		if err != nil {
			var zero T
			return zero, err
		}
		value, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[T])
		if errors.Is(err, pgx.ErrNoRows) {
			err = notFound
		}
		return value, err
	}
}

var (
	oneListing = one[domain.Listing](domain.ErrListingNotFound)
	oneOrder   = one[domain.Order](domain.ErrOrderNotFound)
)

func (s *Store) ListOpenListings(ctx context.Context, item domain.ItemID, limit int) ([]domain.Listing, error) {
	return many[domain.Listing](s.pool.Query(ctx, selectListing+`WHERE l.status = 'open' AND l.remaining > 0 AND ($1 = '' OR l.item_id = $1)
		ORDER BY l.unit_price, l.id LIMIT $2`, string(item), limit))
}

func (s *Store) ListListingsBySeller(ctx context.Context, seller domain.PlayerID, limit int) ([]domain.Listing, error) {
	return many[domain.Listing](s.pool.Query(ctx, selectListing+"WHERE l.seller_id = $1 ORDER BY l.id DESC LIMIT $2", seller, limit))
}

func (s *Store) GetOrder(ctx context.Context, id domain.OrderID) (domain.Order, error) {
	return oneOrder(s.pool.Query(ctx, selectOrder+"WHERE o.id = $1", id))
}

func (s *Store) ListOrdersByBuyer(ctx context.Context, buyer domain.PlayerID, limit int) ([]domain.Order, error) {
	return many[domain.Order](s.pool.Query(ctx, selectOrder+"WHERE o.buyer_id = $1 ORDER BY o.id DESC LIMIT $2", buyer, limit))
}

func (s *Store) ListMarketPrices(ctx context.Context, since time.Time) ([]application.MarketPrice, error) {
	// 平均は数量で重み付けし、divで端数を切り捨てる
	return many[application.MarketPrice](s.pool.Query(ctx, `
		SELECT l.item_id,
			(array_agg(l.unit_price ORDER BY o.completed_at DESC, o.id DESC))[1],
			div(sum(o.total) FILTER (WHERE o.completed_at > $1), sum(o.quantity) FILTER (WHERE o.completed_at > $1))::bigint,
			coalesce(sum(o.quantity) FILTER (WHERE o.completed_at > $1), 0)::bigint
		FROM orders o JOIN listings l ON l.id = o.listing_id
		WHERE o.status = 'completed'
		GROUP BY l.item_id ORDER BY l.item_id`, since))
}

func (t transaction) AddListing(ctx context.Context, l domain.Listing, key string, requestedAt time.Time) (bool, error) {
	tag, err := t.tx.Exec(ctx, `INSERT INTO listings (id, seller_id, idempotency_key, item_id, unit_price, quantity, remaining, status, reject_reason, requested_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10) ON CONFLICT (seller_id, idempotency_key) DO NOTHING`,
		l.ID, l.Seller, key, l.Item, l.UnitPrice, l.Quantity, l.Remaining, l.Status, l.RejectReason, requestedAt)
	return tag.RowsAffected() == 1, err
}

func (t transaction) FindListingByKey(ctx context.Context, seller domain.PlayerID, key string) (domain.Listing, error) {
	return oneListing(t.tx.Query(ctx, selectListing+"WHERE l.seller_id = $1 AND l.idempotency_key = $2", seller, key))
}

func (t transaction) LockListing(ctx context.Context, id domain.ListingID) (domain.Listing, error) {
	return oneListing(t.tx.Query(ctx, selectListing+"WHERE l.id = $1 FOR UPDATE", id))
}

func (t transaction) LockStalledListings(ctx context.Context, before time.Time, limit int) ([]domain.Listing, error) {
	// 進行中の注文がある取り下げは、注文の結果を待っているため除く
	return many[domain.Listing](t.tx.Query(ctx, selectListing+`WHERE l.requested_at <= $1 AND (l.status = 'reserving' OR
			(l.status = 'withdrawing' AND NOT EXISTS (SELECT 1 FROM orders o WHERE o.listing_id = l.id AND `+active+`)))
		ORDER BY l.requested_at LIMIT $2 FOR UPDATE SKIP LOCKED`, before, limit))
}

func (t transaction) SaveListing(ctx context.Context, l domain.Listing, requestedAt time.Time) error {
	_, err := t.tx.Exec(ctx, "UPDATE listings SET remaining = $2, status = $3, reject_reason = $4, requested_at = $5 WHERE id = $1",
		l.ID, l.Remaining, l.Status, l.RejectReason, requestedAt)
	return err
}

func (t transaction) CountActiveOrders(ctx context.Context, listing domain.ListingID) (count int, err error) {
	err = t.tx.QueryRow(ctx, "SELECT count(*) FROM orders o WHERE o.listing_id = $1 AND "+active, listing).Scan(&count)
	return count, err
}

func (t transaction) AddOrder(ctx context.Context, o domain.Order, key string, requestedAt time.Time) error {
	_, err := t.tx.Exec(ctx, `INSERT INTO orders (id, listing_id, buyer_id, idempotency_key, quantity, total, status, cancel_reason, requested_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
		o.ID, o.Listing, o.Buyer, key, o.Quantity, o.Total, o.Status, o.CancelReason, requestedAt)
	return err
}

func (t transaction) FindOrderByKey(ctx context.Context, buyer domain.PlayerID, key string) (domain.Order, error) {
	return oneOrder(t.tx.Query(ctx, selectOrder+"WHERE o.buyer_id = $1 AND o.idempotency_key = $2", buyer, key))
}

func (t transaction) FindOrder(ctx context.Context, id domain.OrderID) (domain.Order, error) {
	return oneOrder(t.tx.Query(ctx, selectOrder+"WHERE o.id = $1", id))
}

func (t transaction) LockStalledOrders(ctx context.Context, before time.Time, limit int) ([]domain.Order, error) {
	// 注文を進める処理と重ならないよう、出品もロックする
	return many[domain.Order](t.tx.Query(ctx, selectOrder+"WHERE o.requested_at <= $1 AND "+active+
		" ORDER BY o.requested_at LIMIT $2 FOR UPDATE SKIP LOCKED", before, limit))
}

func (t transaction) SaveOrder(ctx context.Context, o domain.Order, requestedAt time.Time) error {
	_, err := t.tx.Exec(ctx, `UPDATE orders SET status = $2, cancel_reason = $3, requested_at = $4,
		completed_at = CASE WHEN $2 = 'completed' THEN $4::timestamptz END WHERE id = $1`, o.ID, string(o.Status), o.CancelReason, requestedAt)
	return err
}

package persistence

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/townseed/townseed/services/shop/internal/application"
	"github.com/townseed/townseed/services/shop/internal/domain"
)

const (
	shopColumns    = "s.id::text, s.parcel_id::text, p.owner_id, s.price, s.status, s.cancel_reason, p.transfer_id IS NOT NULL"
	displayColumns = "id::text, shop_id::text, player_id, shelf, item_id, unit_price, quantity, remaining, status, reject_reason"
	selectShop     = "SELECT " + shopColumns + " FROM shops s JOIN parcels p ON p.id = s.parcel_id "
	selectDisplay  = "SELECT " + displayColumns + " FROM displays "
	selectSale     = "SELECT id::text, purchase_id::text, display_id::text, player_id, quantity, total, tax, date, status FROM sales "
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
	oneParcel  = one[domain.Parcel](domain.ErrParcelNotFound)
	oneShop    = one[domain.Shop](domain.ErrShopNotFound)
	oneDisplay = one[domain.Display](domain.ErrDisplayNotFound)
	oneSale    = one[domain.Sale](domain.ErrSaleNotFound)
)

func (s *Store) ListShops(ctx context.Context, player domain.PlayerID) ([]application.ShopState, error) {
	// IDは受け付けた順に大きくなる。前の所有者が取り消された設置は含めない
	shops, err := many[domain.Shop](s.pool.Query(ctx, "SELECT DISTINCT ON (s.parcel_id) "+shopColumns+
		` FROM shops s JOIN parcels p ON p.id = s.parcel_id
		WHERE p.owner_id = $1 AND s.status <> 'removed' AND (s.status <> 'cancelled' OR s.player_id = $1)
		ORDER BY s.parcel_id, s.id DESC`, player))
	if err != nil {
		return nil, err
	}
	states := make([]application.ShopState, len(shops))
	ids := make([]string, len(shops))
	for i, shop := range shops {
		states[i].Shop, ids[i] = shop, string(shop.ID)
	}
	displays, err := many[domain.Display](s.pool.Query(ctx, "SELECT DISTINCT ON (shop_id, shelf) "+displayColumns+
		" FROM displays WHERE shop_id = ANY($1::uuid[]) AND player_id = $2 ORDER BY shop_id, shelf, id DESC", ids, player))
	if err != nil {
		return nil, err
	}
	for _, display := range displays {
		for i := range states {
			if states[i].Shop.ID == display.Shop {
				states[i].Displays = append(states[i].Displays, display)
			}
		}
	}
	return states, nil
}

func (t transaction) exists(ctx context.Context, query string, args ...any) (exists bool, err error) {
	err = t.tx.QueryRow(ctx, "SELECT EXISTS ("+query+")", args...).Scan(&exists)
	return exists, err
}

func (t transaction) SaveParcel(ctx context.Context, p domain.Parcel) (bool, error) {
	tag, err := t.tx.Exec(ctx, `INSERT INTO parcels (id, owner_id, business, transfer_id, version) VALUES ($1, $2, $3, nullif($4, '')::uuid, $5)
		ON CONFLICT (id) DO UPDATE SET owner_id = excluded.owner_id, business = excluded.business,
			transfer_id = excluded.transfer_id, version = excluded.version
		WHERE parcels.version < excluded.version`, p.ID, p.Owner, p.Business, p.Transfer, p.Version)
	return tag.RowsAffected() == 1, err
}

func (t transaction) LockParcel(ctx context.Context, id domain.ParcelID) (domain.Parcel, error) {
	return oneParcel(t.tx.Query(ctx, "SELECT id::text, owner_id, business, coalesce(transfer_id::text, ''), version FROM parcels WHERE id = $1 FOR UPDATE", id))
}

func (t transaction) IsParcelInUse(ctx context.Context, id domain.ParcelID) (inUse bool, err error) {
	var shop domain.ShopID
	var status domain.ShopStatus
	err = t.tx.QueryRow(ctx, "SELECT id::text, status FROM shops WHERE parcel_id = $1 AND status NOT IN ('cancelled', 'removed') FOR UPDATE", id).
		Scan(&shop, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil || status != domain.ShopReady {
		return true, err
	}
	// ロックを待つ間に変わった可能性があるため、ロックした後に読む
	err = t.tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM displays WHERE shop_id = $1 AND status IN ('reserving', 'open', 'withdrawing'))", shop).Scan(&inUse)
	return inUse, err
}

func (t transaction) RemoveShop(ctx context.Context, parcel domain.ParcelID) (id domain.ShopID, err error) {
	err = t.tx.QueryRow(ctx, "UPDATE shops SET status = 'removed' WHERE parcel_id = $1 AND status NOT IN ('cancelled', 'removed') RETURNING id::text", parcel).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		err = domain.ErrShopNotFound
	}
	return id, err
}

func (t transaction) HasShop(ctx context.Context, parcel domain.ParcelID) (bool, error) {
	return t.exists(ctx, "SELECT 1 FROM shops WHERE parcel_id = $1 AND status NOT IN ('cancelled', 'removed')", parcel)
}

func (t transaction) FindShopByKey(ctx context.Context, player domain.PlayerID, key string) (domain.Shop, error) {
	return oneShop(t.tx.Query(ctx, selectShop+"WHERE s.player_id = $1 AND s.idempotency_key = $2", player, key))
}

func (t transaction) LockShop(ctx context.Context, id domain.ShopID) (domain.Shop, error) {
	if _, err := t.tx.Exec(ctx, "SELECT 1 FROM shops WHERE id = $1 FOR UPDATE", id); err != nil {
		return domain.Shop{}, err
	}
	// ロックを待つ間に変わった可能性があるため、所有者と売買の有無は、ロックした後に読む
	return oneShop(t.tx.Query(ctx, selectShop+"WHERE s.id = $1", id))
}

func (t transaction) LockStalledShops(ctx context.Context, before time.Time, limit int) ([]domain.Shop, error) {
	return many[domain.Shop](t.tx.Query(ctx, selectShop+`WHERE s.status IN ('pending', 'paying') AND s.requested_at <= $1
		ORDER BY s.requested_at LIMIT $2 FOR UPDATE OF s SKIP LOCKED`, before, limit))
}

func (t transaction) AddShop(ctx context.Context, s domain.Shop, key string, requestedAt time.Time) error {
	_, err := t.tx.Exec(ctx, `INSERT INTO shops (id, parcel_id, player_id, idempotency_key, price, status, cancel_reason, requested_at, version)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, (SELECT coalesce(max(version), 0) FROM shops WHERE parcel_id = $2))`, s.ID, s.Parcel, s.Owner, key, s.Price, s.Status, s.CancelReason, requestedAt)
	return err
}

func (t transaction) SaveShop(ctx context.Context, s domain.Shop, requestedAt time.Time) error {
	_, err := t.tx.Exec(ctx, "UPDATE shops SET status = $2, cancel_reason = $3, requested_at = $4 WHERE id = $1",
		s.ID, s.Status, s.CancelReason, requestedAt)
	return err
}

func (t transaction) IsOccupied(ctx context.Context, shop domain.ShopID, shelf int64) (bool, error) {
	return t.exists(ctx, "SELECT 1 FROM displays WHERE shop_id = $1 AND shelf = $2 AND status IN ('reserving', 'open', 'withdrawing')", shop, shelf)
}

func (t transaction) FindDisplayByKey(ctx context.Context, player domain.PlayerID, key string) (domain.Display, error) {
	return oneDisplay(t.tx.Query(ctx, selectDisplay+"WHERE player_id = $1 AND idempotency_key = $2", player, key))
}

func (t transaction) LockDisplay(ctx context.Context, id domain.DisplayID) (domain.Display, error) {
	return oneDisplay(t.tx.Query(ctx, selectDisplay+"WHERE id = $1 FOR UPDATE", id))
}

func (t transaction) LockDisplayOfSale(ctx context.Context, id domain.SaleID) (domain.Display, error) {
	return oneDisplay(t.tx.Query(ctx, selectDisplay+"WHERE id = (SELECT display_id FROM sales WHERE id = $1) FOR UPDATE", id))
}

func (t transaction) LockCheapestDisplays(ctx context.Context, item domain.ItemID, limit int64) ([]domain.Display, error) {
	return many[domain.Display](t.tx.Query(ctx, selectDisplay+`WHERE item_id = $1 AND status = 'open' AND remaining > 0
		ORDER BY unit_price, coalesce((SELECT r.price FROM shops s JOIN reference_prices r ON r.parcel_id = s.parcel_id
			WHERE s.id = displays.shop_id), 0) DESC, id LIMIT $2 FOR UPDATE`, item, limit))
}

func (t transaction) SaveReferencePrices(ctx context.Context, date int64, prices map[domain.ParcelID]domain.Money) error {
	parcels, values := make([]string, 0, len(prices)), make([]int64, 0, len(prices))
	for parcel, price := range prices {
		parcels, values = append(parcels, string(parcel)), append(values, int64(price))
	}
	// 同時に届いても待ち合わないよう、常に区画の順で保存する
	_, err := t.tx.Exec(ctx, `INSERT INTO reference_prices (parcel_id, price, date)
		SELECT p.parcel_id, p.price, $3 FROM unnest($1::uuid[], $2::bigint[]) AS p (parcel_id, price) ORDER BY 1
		ON CONFLICT (parcel_id) DO UPDATE SET price = excluded.price, date = excluded.date
		WHERE reference_prices.date <= excluded.date`, parcels, values, date)
	return err
}

func (t transaction) LockStalledDisplays(ctx context.Context, before time.Time, limit int) ([]domain.Display, error) {
	return many[domain.Display](t.tx.Query(ctx, selectDisplay+`WHERE requested_at <= $1 AND (status = 'reserving' OR (status = 'withdrawing'
			AND NOT EXISTS (SELECT 1 FROM sales WHERE display_id = displays.id AND sales.status IN ('holding', 'issuing'))))
		ORDER BY requested_at LIMIT $2 FOR UPDATE SKIP LOCKED`, before, limit))
}

func (t transaction) AddDisplay(ctx context.Context, d domain.Display, key string, requestedAt time.Time) error {
	_, err := t.tx.Exec(ctx, `INSERT INTO displays (id, shop_id, player_id, idempotency_key, shelf, item_id, unit_price, quantity, remaining, status, reject_reason, requested_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)`,
		d.ID, d.Shop, d.Player, key, d.Shelf, d.Item, d.UnitPrice, d.Quantity, d.Remaining, d.Status, d.RejectReason, requestedAt)
	return err
}

func (t transaction) SaveDisplay(ctx context.Context, d domain.Display, requestedAt time.Time) error {
	_, err := t.tx.Exec(ctx, "UPDATE displays SET remaining = $2, status = $3, reject_reason = $4, requested_at = $5 WHERE id = $1",
		d.ID, d.Remaining, d.Status, d.RejectReason, requestedAt)
	return err
}

func (t transaction) AddPurchase(ctx context.Context, id domain.PurchaseID) (bool, error) {
	tag, err := t.tx.Exec(ctx, "INSERT INTO purchases (id) VALUES ($1) ON CONFLICT DO NOTHING", id)
	return tag.RowsAffected() == 1, err
}

func (t transaction) DecidePurchase(ctx context.Context, id domain.PurchaseID) (bought int64, decided bool, err error) {
	// ほかの販売の結果を同時に処理していても見落とさないよう、ロックした後に数える
	if _, err := t.tx.Exec(ctx, "SELECT 1 FROM purchases WHERE id = $1 FOR UPDATE", id); err != nil {
		return 0, false, err
	}
	err = t.tx.QueryRow(ctx, `UPDATE purchases SET bought = (SELECT coalesce(sum(quantity), 0) FROM sales WHERE purchase_id = $1 AND status <> 'cancelled')
		WHERE id = $1 AND NOT EXISTS (SELECT 1 FROM sales WHERE purchase_id = $1 AND status = 'holding') RETURNING bought`, id).Scan(&bought)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, false, nil
	}
	return bought, err == nil, err
}

func (t transaction) HasPendingSale(ctx context.Context, display domain.DisplayID) (bool, error) {
	return t.exists(ctx, "SELECT 1 FROM sales WHERE display_id = $1 AND status IN ('holding', 'issuing')", display)
}

func (t transaction) LockSale(ctx context.Context, id domain.SaleID) (domain.Sale, error) {
	return oneSale(t.tx.Query(ctx, selectSale+"WHERE id = $1 FOR UPDATE", id))
}

func (t transaction) LockStalledSales(ctx context.Context, before time.Time, limit int) ([]domain.Sale, error) {
	return many[domain.Sale](t.tx.Query(ctx, selectSale+`WHERE status IN ('holding', 'issuing', 'paying') AND requested_at <= $1
		ORDER BY requested_at LIMIT $2 FOR UPDATE SKIP LOCKED`, before, limit))
}

func (t transaction) AddSale(ctx context.Context, s domain.Sale, requestedAt time.Time) error {
	_, err := t.tx.Exec(ctx, `INSERT INTO sales (id, purchase_id, display_id, player_id, quantity, total, tax, date, status, requested_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`, s.ID, s.Purchase, s.Display, s.Player, s.Quantity, s.Total, s.Tax, s.Date, s.Status, requestedAt)
	return err
}

func (t transaction) SaveSale(ctx context.Context, s domain.Sale, requestedAt time.Time) error {
	_, err := t.tx.Exec(ctx, "UPDATE sales SET status = $2, requested_at = $3 WHERE id = $1", s.ID, s.Status, requestedAt)
	return err
}

func (t transaction) RefreshShopView(ctx context.Context, id domain.ShopID, visits int64) (application.ShopView, error) {
	view := application.ShopView{Shop: id}
	err := t.tx.QueryRow(ctx, "UPDATE shops SET version = version + 1, visits = visits + $2 WHERE id = $1 RETURNING parcel_id::text, visits, status = 'removed', version", id, visits).
		Scan(&view.Parcel, &view.Visits, &view.Removed, &view.Version)
	if err != nil {
		return view, err
	}
	// ロックを待つ間に変わった可能性があるため、ロックした後に読む
	view.Stocked, err = t.exists(ctx, "SELECT 1 FROM displays WHERE shop_id = $1 AND status IN ('open', 'withdrawing')", id)
	return view, err
}

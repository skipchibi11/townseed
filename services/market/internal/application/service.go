// Package application はMarketサービスのユースケースを提供する。
package application

import (
	"context"
	"errors"
	"time"
	"uuid"

	"github.com/townseed/townseed/services/market/internal/domain"
)

// ErrKeyReused は、同じIdempotency-Keyが別の内容で使われたことを表す。
var ErrKeyReused = errors.New("idempotency key was used for another request")

const (
	// PageSize は、一覧を1回に返す最大件数。
	PageSize = 100
	// StalledAfter は、依頼の結果が届かないとみなすまでの時間。
	StalledAfter = 30 * time.Second
	resendLimit  = 100

	averagePeriodInGame = 7 * 24 * time.Hour
)

// Clock は現在時刻を返す。
type Clock func() time.Time

type Store interface {
	InTx(ctx context.Context, fn func(Tx) error) error
	// ListOpenListings は、注文できる出品を安い順に返す。itemが空ならすべての品目を返す。
	ListOpenListings(ctx context.Context, item domain.ItemID, limit int) ([]domain.Listing, error)
	// ListListingsBySeller は、終わったものを含む出品を新しい順に返す。
	ListListingsBySeller(ctx context.Context, seller domain.PlayerID, limit int) ([]domain.Listing, error)
	// GetOrder は、なければErrOrderNotFoundを返す。
	GetOrder(ctx context.Context, id domain.OrderID) (domain.Order, error)
	ListOrdersByBuyer(ctx context.Context, buyer domain.PlayerID, limit int) ([]domain.Order, error)
	// ListMarketPrices は、sinceより後に成立した取引から平均を求める。
	ListMarketPrices(ctx context.Context, since time.Time) ([]MarketPrice, error)
}

type Tx interface {
	MarkProcessed(ctx context.Context, eventID string) (bool, error)
	// AddListing は、同じキーの出品があればfalseを返す。
	AddListing(ctx context.Context, listing domain.Listing, key string, requestedAt time.Time) (bool, error)
	FindListingByKey(ctx context.Context, seller domain.PlayerID, key string) (domain.Listing, error)
	// LockListing は出品をロックして返す。なければErrListingNotFoundを返す。
	// 注文を変える処理は、先に出品をロックする。
	LockListing(ctx context.Context, id domain.ListingID) (domain.Listing, error)
	// LockStalledListings は、最後の依頼がbefore以前で、Inventoryの結果を待っている出品を返す。
	LockStalledListings(ctx context.Context, before time.Time, limit int) ([]domain.Listing, error)
	SaveListing(ctx context.Context, listing domain.Listing, requestedAt time.Time) error
	CountActiveOrders(ctx context.Context, listing domain.ListingID) (int, error)
	AddOrder(ctx context.Context, order domain.Order, key string, requestedAt time.Time) error
	// FindOrderByKey は、キーが未使用ならErrOrderNotFoundを返す。
	FindOrderByKey(ctx context.Context, buyer domain.PlayerID, key string) (domain.Order, error)
	// FindOrder は、なければErrOrderNotFoundを返す。
	FindOrder(ctx context.Context, id domain.OrderID) (domain.Order, error)
	// LockStalledOrders は、最後の依頼がbefore以前で終わっていない注文を返す。
	LockStalledOrders(ctx context.Context, before time.Time, limit int) ([]domain.Order, error)
	// SaveOrder は状態と、最後に依頼した時刻を保存する。完了した注文では、その時刻を成立の時刻とする。
	SaveOrder(ctx context.Context, order domain.Order, requestedAt time.Time) error
	AppendEvent(ctx context.Context, event Event) error
}

// MarketPrice は、成立した取引から集計した品目ごとの価格。
type MarketPrice struct {
	Item    domain.ItemID
	Last    domain.Money
	Average *domain.Money // 期間内に取引がなければnil
	Volume  int64         // 期間内に取引された数量
}

type Service struct {
	store         Store
	now           Clock
	averagePeriod time.Duration
}

// NewService の gameTimeRate は、現実の1秒で進むゲーム内の秒数。
func NewService(store Store, now Clock, gameTimeRate int64) *Service {
	return &Service{store, now, averagePeriodInGame / time.Duration(gameTimeRate)}
}

func (s *Service) ListOpenListings(ctx context.Context, item domain.ItemID) ([]domain.Listing, error) {
	return s.store.ListOpenListings(ctx, item, PageSize)
}

func (s *Service) ListMyListings(ctx context.Context, seller domain.PlayerID) ([]domain.Listing, error) {
	return s.store.ListListingsBySeller(ctx, seller, PageSize)
}

func (s *Service) ListMyOrders(ctx context.Context, buyer domain.PlayerID) ([]domain.Order, error) {
	return s.store.ListOrdersByBuyer(ctx, buyer, PageSize)
}

// GetOrder は自分の注文を返す。ほかのプレイヤーの注文は、存在しないものとして扱う。
func (s *Service) GetOrder(ctx context.Context, buyer domain.PlayerID, id domain.OrderID) (domain.Order, error) {
	order, err := s.store.GetOrder(ctx, id)
	if err == nil && order.Buyer != buyer {
		return domain.Order{}, domain.ErrOrderNotFound
	}
	return order, err
}

// ListMarketPrices は、直近の価格と、ゲーム内7日間の平均を返す。
func (s *Service) ListMarketPrices(ctx context.Context) ([]MarketPrice, error) {
	return s.store.ListMarketPrices(ctx, s.now().Add(-s.averagePeriod))
}

// CreateListing は出品を受け付ける。販売は、Inventoryが在庫を引き当てた後に始まる。
// 同じキーでの再送には、最初に受け付けた出品を返す。
func (s *Service) CreateListing(ctx context.Context, seller domain.PlayerID, item domain.ItemID, unitPrice domain.Money, quantity int64, key string) (listing domain.Listing, err error) {
	listing, err = domain.NewListing(domain.ListingID(uuid.NewV7().String()), seller, item, unitPrice, quantity)
	if err != nil {
		return listing, err
	}
	err = s.store.InTx(ctx, func(tx Tx) error {
		added, err := tx.AddListing(ctx, listing, key, s.now())
		if err != nil {
			return err
		}
		if added {
			return s.requestForListing(ctx, tx, listing)
		}
		existing, err := tx.FindListingByKey(ctx, seller, key)
		if err != nil {
			return err
		}
		if existing.Item != item || existing.UnitPrice != unitPrice || existing.Quantity != quantity {
			return ErrKeyReused
		}
		listing = existing
		return nil
	})
	return listing, err
}

// WithdrawListing は新しい注文を止める。売れ残りは、進行中の注文が終わってから在庫に戻る。
func (s *Service) WithdrawListing(ctx context.Context, player domain.PlayerID, id domain.ListingID) (listing domain.Listing, err error) {
	err = s.store.InTx(ctx, func(tx Tx) error {
		if listing, err = tx.LockListing(ctx, id); err != nil {
			return err
		}
		changed, err := listing.Withdraw(player)
		if err != nil || !changed {
			return err
		}
		return s.saveAndSettleListing(ctx, tx, &listing)
	})
	return listing, err
}

// PlaceOrder は注文を受け付け、代金の確保を依頼する。
// 同じキーでの再送には、最初に受け付けた注文を返す。
func (s *Service) PlaceOrder(ctx context.Context, buyer domain.PlayerID, id domain.ListingID, quantity int64, key string) (order domain.Order, err error) {
	err = s.store.InTx(ctx, func(tx Tx) error {
		listing, err := tx.LockListing(ctx, id)
		if err != nil {
			return err
		}
		existing, err := tx.FindOrderByKey(ctx, buyer, key)
		if err == nil {
			if existing.Listing != id || existing.Quantity != quantity {
				return ErrKeyReused
			}
			order = existing
			return nil
		}
		if !errors.Is(err, domain.ErrOrderNotFound) {
			return err
		}
		if order, err = listing.PlaceOrder(domain.OrderID(uuid.NewV7().String()), buyer, quantity); err != nil {
			return err
		}
		if err := tx.SaveListing(ctx, listing, s.now()); err != nil {
			return err
		}
		if err := tx.AddOrder(ctx, order, key, s.now()); err != nil {
			return err
		}
		return s.requestForOrder(ctx, tx, order)
	})
	return order, err
}

// saveAndSettleListing は、進行中の注文が残っていなければ、完売にするか引当の解除を依頼して保存する。
func (s *Service) saveAndSettleListing(ctx context.Context, tx Tx, listing *domain.Listing) error {
	active, err := tx.CountActiveOrders(ctx, listing.ID)
	if err != nil {
		return err
	}
	listing.CloseIfSoldOut(active)
	if err := tx.SaveListing(ctx, *listing, s.now()); err != nil {
		return err
	}
	if listing.ReadyToRelease(active) {
		return s.requestForListing(ctx, tx, *listing)
	}
	return nil
}

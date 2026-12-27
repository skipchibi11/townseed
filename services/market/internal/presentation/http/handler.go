// Package httpapi はMarketサービスのHTTP APIを提供する。契約は contracts/openapi/market.yaml。
package httpapi

import (
	"errors"
	"log/slog"
	"net/http"
	"uuid"

	"github.com/townseed/townseed/services/market/internal/application"
	"github.com/townseed/townseed/services/market/internal/domain"
)

// ほかのプレイヤーのIDは公開せず、自分の出品かどうかだけを返す。
type listingBody struct {
	ID           domain.ListingID     `json:"id"`
	Item         domain.ItemID        `json:"item"`
	UnitPrice    domain.Money         `json:"unitPrice"`
	Quantity     int64                `json:"quantity"`
	Remaining    int64                `json:"remaining"`
	Status       domain.ListingStatus `json:"status"`
	RejectReason *string              `json:"rejectReason"`
	Mine         bool                 `json:"mine"`
}

type orderBody struct {
	ID           domain.OrderID     `json:"id"`
	ListingID    domain.ListingID   `json:"listingId"`
	Item         domain.ItemID      `json:"item"`
	Quantity     int64              `json:"quantity"`
	Total        domain.Money       `json:"total"`
	Status       domain.OrderStatus `json:"status"`
	CancelReason *string            `json:"cancelReason"`
}

type marketPriceBody struct {
	Item         domain.ItemID `json:"item"`
	LastPrice    domain.Money  `json:"lastPrice"`
	AveragePrice *domain.Money `json:"averagePrice"`
	Volume       int64         `json:"volume"`
}

func optional(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

func newListingBody(l domain.Listing, playerID string) listingBody {
	return listingBody{l.ID, l.Item, l.UnitPrice, l.Quantity, l.Remaining, l.Status, optional(l.RejectReason), l.Seller == domain.PlayerID(playerID)}
}

func newOrderBody(o domain.Order) orderBody {
	return orderBody{o.ID, o.Listing, o.Item, o.Quantity, o.Total, o.Status, optional(o.CancelReason)}
}

type handler struct {
	service *application.Service
	logger  *slog.Logger
}

// NewHandler はMarketサービスのルーティングを組み立てる。
func NewHandler(service *application.Service, database Pinger, authenticate Authenticate, logger *slog.Logger) http.Handler {
	h := handler{service, logger}
	mux := http.NewServeMux()
	registerHealth(mux, database, logger)
	for pattern, handle := range map[string]playerHandler{
		"GET /v1/listings":                  h.listListings,
		"GET /v1/listings/mine":             h.listMyListings,
		"POST /v1/listings":                 h.createListing,
		"POST /v1/listings/{id}/withdrawal": h.withdrawListing,
		"POST /v1/listings/{id}/orders":     h.placeOrder,
		"GET /v1/orders":                    h.listOrders,
		"GET /v1/orders/{id}":               h.getOrder,
		"GET /v1/market-prices":             h.listMarketPrices,
	} {
		mux.HandleFunc(pattern, requirePlayer(authenticate, logger, handle))
	}
	return mux
}

func (h handler) listListings(w http.ResponseWriter, r *http.Request, playerID string) {
	listings, err := h.service.ListOpenListings(r.Context(), domain.ItemID(r.URL.Query().Get("item")))
	h.writeListings(w, r, playerID, listings, err)
}

func (h handler) listMyListings(w http.ResponseWriter, r *http.Request, playerID string) {
	listings, err := h.service.ListMyListings(r.Context(), domain.PlayerID(playerID))
	h.writeListings(w, r, playerID, listings, err)
}

func (h handler) writeListings(w http.ResponseWriter, r *http.Request, playerID string, listings []domain.Listing, err error) {
	if err != nil {
		h.fail(w, r, err)
		return
	}
	body := make([]listingBody, len(listings))
	for i, l := range listings {
		body[i] = newListingBody(l, playerID)
	}
	writeJSON(w, http.StatusOK, map[string]any{"listings": body})
}

func (h handler) createListing(w http.ResponseWriter, r *http.Request, playerID string) {
	var body struct {
		Item      domain.ItemID `json:"item"`
		UnitPrice domain.Money  `json:"unitPrice"`
		Quantity  int64         `json:"quantity"`
	}
	if !decode(w, r, &body) {
		return
	}
	key, ok := idempotencyKey(w, r)
	if !ok {
		return
	}
	listing, err := h.service.CreateListing(r.Context(), domain.PlayerID(playerID), body.Item, body.UnitPrice, body.Quantity, key)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, newListingBody(listing, playerID))
}

func (h handler) withdrawListing(w http.ResponseWriter, r *http.Request, playerID string) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		h.fail(w, r, domain.ErrListingNotFound)
		return
	}
	listing, err := h.service.WithdrawListing(r.Context(), domain.PlayerID(playerID), domain.ListingID(id.String()))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, newListingBody(listing, playerID))
}

func (h handler) placeOrder(w http.ResponseWriter, r *http.Request, playerID string) {
	var body struct {
		Quantity int64 `json:"quantity"`
	}
	if !decode(w, r, &body) {
		return
	}
	key, ok := idempotencyKey(w, r)
	if !ok {
		return
	}
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		h.fail(w, r, domain.ErrListingNotFound)
		return
	}
	order, err := h.service.PlaceOrder(r.Context(), domain.PlayerID(playerID), domain.ListingID(id.String()), body.Quantity, key)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, newOrderBody(order))
}

func (h handler) listOrders(w http.ResponseWriter, r *http.Request, playerID string) {
	orders, err := h.service.ListMyOrders(r.Context(), domain.PlayerID(playerID))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	body := make([]orderBody, len(orders))
	for i, o := range orders {
		body[i] = newOrderBody(o)
	}
	writeJSON(w, http.StatusOK, map[string]any{"orders": body})
}

func (h handler) getOrder(w http.ResponseWriter, r *http.Request, playerID string) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		h.fail(w, r, domain.ErrOrderNotFound)
		return
	}
	order, err := h.service.GetOrder(r.Context(), domain.PlayerID(playerID), domain.OrderID(id.String()))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, newOrderBody(order))
}

func (h handler) listMarketPrices(w http.ResponseWriter, r *http.Request, _ string) {
	prices, err := h.service.ListMarketPrices(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	body := make([]marketPriceBody, len(prices))
	for i, p := range prices {
		body[i] = marketPriceBody{p.Item, p.Last, p.Average, p.Volume}
	}
	writeJSON(w, http.StatusOK, map[string]any{"marketPrices": body})
}

func idempotencyKey(w http.ResponseWriter, r *http.Request) (string, bool) {
	key, err := uuid.Parse(r.Header.Get("Idempotency-Key"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "idempotency_key_required", "Idempotency-KeyヘッダーにUUIDを指定してください")
		return "", false
	}
	return key.String(), true
}

func (h handler) fail(w http.ResponseWriter, r *http.Request, err error) {
	for _, known := range []struct {
		err           error
		status        int
		code, message string
	}{
		{domain.ErrInvalidListing, http.StatusUnprocessableEntity, "invalid_listing", "品目、価格、数量を確かめてください"},
		{domain.ErrInvalidQuantity, http.StatusUnprocessableEntity, "invalid_quantity", "数量は1以上で指定してください"},
		{domain.ErrListingNotFound, http.StatusNotFound, "listing_not_found", "出品が見つかりません"},
		{domain.ErrOrderNotFound, http.StatusNotFound, "order_not_found", "注文が見つかりません"},
		{domain.ErrNotSeller, http.StatusForbidden, "not_seller", "自分の出品だけを取り下げられます"},
		{domain.ErrListingNotOpen, http.StatusConflict, "listing_not_open", "この出品は販売中ではありません"},
		{domain.ErrOwnListing, http.StatusConflict, "own_listing", "自分の出品は購入できません"},
		{domain.ErrInsufficientRemaining, http.StatusConflict, "insufficient_remaining", "残りの数が足りません"},
		{application.ErrKeyReused, http.StatusUnprocessableEntity, "idempotency_key_reused", "同じIdempotency-Keyが別の内容で使われています"},
	} {
		if errors.Is(err, known.err) {
			writeError(w, known.status, known.code, known.message)
			return
		}
	}
	writeInternalError(w, r, h.logger, err)
}

// Package httpapi はShopサービスのHTTP APIを提供する。契約は contracts/openapi/shop.yaml。
package httpapi

import (
	"errors"
	"log/slog"
	"net/http"
	"uuid"

	"github.com/townseed/townseed/services/shop/internal/application"
	"github.com/townseed/townseed/services/shop/internal/domain"
)

type goodsBody struct {
	Item      domain.ItemID `json:"item"`
	BasePrice domain.Money  `json:"basePrice"`
}

type shopBody struct {
	ID           domain.ShopID     `json:"id"`
	ParcelID     domain.ParcelID   `json:"parcelId"`
	Price        domain.Money      `json:"price"`
	Status       domain.ShopStatus `json:"status"`
	CancelReason *string           `json:"cancelReason"`
	Displays     []displayBody     `json:"displays"`
}

type displayBody struct {
	ID           domain.DisplayID     `json:"id"`
	ShopID       domain.ShopID        `json:"shopId"`
	Shelf        int64                `json:"shelf"`
	Item         domain.ItemID        `json:"item"`
	UnitPrice    domain.Money         `json:"unitPrice"`
	Quantity     int64                `json:"quantity"`
	Remaining    int64                `json:"remaining"`
	Status       domain.DisplayStatus `json:"status"`
	RejectReason *string              `json:"rejectReason"`
}

func optional(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

func newShopBody(s domain.Shop, displays []domain.Display) shopBody {
	body := shopBody{ID: s.ID, ParcelID: s.Parcel, Price: s.Price, Status: s.Status, CancelReason: optional(s.CancelReason),
		Displays: make([]displayBody, len(displays))}
	for i, display := range displays {
		body.Displays[i] = newDisplayBody(display)
	}
	return body
}

func newDisplayBody(d domain.Display) displayBody {
	return displayBody{ID: d.ID, ShopID: d.Shop, Shelf: d.Shelf, Item: d.Item, UnitPrice: d.UnitPrice, Quantity: d.Quantity,
		Remaining: d.Remaining, Status: d.Status, RejectReason: optional(d.RejectReason)}
}

type handler struct {
	service *application.Service
	logger  *slog.Logger
}

// NewHandler はShopサービスのルーティングを組み立てる。
func NewHandler(service *application.Service, database Pinger, authenticate Authenticate, logger *slog.Logger) http.Handler {
	h := handler{service, logger}
	mux := http.NewServeMux()
	registerHealth(mux, database, logger)
	for pattern, handle := range map[string]playerHandler{
		"GET /v1/goods":                     h.listGoods,
		"GET /v1/shops":                     h.listShops,
		"POST /v1/shops":                    h.installShop,
		"POST /v1/shops/{id}/displays":      h.placeDisplay,
		"POST /v1/displays/{id}/withdrawal": h.withdrawDisplay,
	} {
		mux.HandleFunc(pattern, requirePlayer(authenticate, logger, handle))
	}
	return mux
}

func (h handler) listGoods(w http.ResponseWriter, _ *http.Request, _ string) {
	goods := domain.AllGoods()
	body := make([]goodsBody, len(goods))
	for i, g := range goods {
		body[i] = goodsBody(g)
	}
	writeJSON(w, http.StatusOK, map[string]any{"goods": body})
}

func (h handler) listShops(w http.ResponseWriter, r *http.Request, playerID string) {
	states, err := h.service.ListShops(r.Context(), domain.PlayerID(playerID))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	body := make([]shopBody, len(states))
	for i, state := range states {
		body[i] = newShopBody(state.Shop, state.Displays)
	}
	seconds, rate := h.service.GameTime()
	writeJSON(w, http.StatusOK, map[string]any{
		"gameTime":        map[string]any{"seconds": seconds, "rate": rate},
		"price":           domain.ShopPrice,
		"shelves":         domain.Shelves,
		"salesTaxPercent": domain.SalesTaxPercent,
		"shops":           body,
	})
}

func (h handler) installShop(w http.ResponseWriter, r *http.Request, playerID string) {
	var body struct {
		ParcelID string `json:"parcelId"`
	}
	if !decode(w, r, &body) {
		return
	}
	key, ok := idempotencyKey(w, r)
	if !ok {
		return
	}
	parcel, err := uuid.Parse(body.ParcelID)
	if err != nil {
		h.fail(w, r, domain.ErrParcelNotFound)
		return
	}
	shop, err := h.service.InstallShop(r.Context(), domain.PlayerID(playerID), domain.ParcelID(parcel.String()), key)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, newShopBody(shop, nil))
}

func (h handler) placeDisplay(w http.ResponseWriter, r *http.Request, playerID string) {
	var body struct {
		Shelf     int64         `json:"shelf"`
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
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		h.fail(w, r, domain.ErrShopNotFound)
		return
	}
	display, err := h.service.PlaceDisplay(r.Context(), domain.PlayerID(playerID), domain.ShopID(id.String()),
		body.Shelf, body.Item, body.UnitPrice, body.Quantity, key)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, newDisplayBody(display))
}

func (h handler) withdrawDisplay(w http.ResponseWriter, r *http.Request, playerID string) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		h.fail(w, r, domain.ErrDisplayNotFound)
		return
	}
	display, err := h.service.WithdrawDisplay(r.Context(), domain.PlayerID(playerID), domain.DisplayID(id.String()))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, newDisplayBody(display))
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
		{domain.ErrUnknownGoods, http.StatusUnprocessableEntity, "unknown_goods", "棚に並べられるのは加工品だけです"},
		{domain.ErrInvalidDisplay, http.StatusUnprocessableEntity, "invalid_display", "棚の番号、価格、数を確認してください"},
		{domain.ErrPriceTooHigh, http.StatusUnprocessableEntity, "price_too_high", "販売価格は基準価格以下にしてください"},
		{domain.ErrParcelNotFound, http.StatusNotFound, "parcel_not_found", "区画が見つかりません"},
		{domain.ErrShopNotFound, http.StatusNotFound, "shop_not_found", "店舗が見つかりません"},
		{domain.ErrDisplayNotFound, http.StatusNotFound, "display_not_found", "棚の商品が見つかりません"},
		{domain.ErrNotOwner, http.StatusForbidden, "not_owner", "自分の区画と店舗だけを使えます"},
		{domain.ErrNotBusiness, http.StatusConflict, "not_business", "店舗は商工業地にだけ設置できます"},
		{domain.ErrInTransfer, http.StatusConflict, "parcel_in_transfer", "この区画は売買の手続き中です"},
		{domain.ErrShopExists, http.StatusConflict, "shop_exists", "この区画にはすでに店舗があります"},
		{domain.ErrShopNotReady, http.StatusConflict, "shop_not_ready", "この店舗はまだ使えません"},
		{domain.ErrShelfOccupied, http.StatusConflict, "shelf_occupied", "この棚にはすでに商品があります"},
		{domain.ErrDisplayNotOpen, http.StatusConflict, "display_not_open", "販売中の商品だけを取り下げられます"},
		{application.ErrKeyReused, http.StatusUnprocessableEntity, "idempotency_key_reused", "同じIdempotency-Keyが別の内容で使われています"},
	} {
		if errors.Is(err, known.err) {
			writeError(w, known.status, known.code, known.message)
			return
		}
	}
	writeInternalError(w, r, h.logger, err)
}

// Package httpapi はLandサービスのHTTP APIを提供する。契約は contracts/openapi/land.yaml。
package httpapi

import (
	"errors"
	"log/slog"
	"net/http"
	"uuid"

	"github.com/townseed/townseed/services/land/internal/application"
	"github.com/townseed/townseed/services/land/internal/domain"
)

// ほかのプレイヤーのIDは公開せず、所有の有無だけを返す。
type parcelBody struct {
	ID        domain.ParcelID `json:"id"`
	X         int             `json:"x"`
	Y         int             `json:"y"`
	Terrain   domain.Terrain  `json:"terrain"`
	Ownership string          `json:"ownership"`
	Use       *domain.LandUse `json:"use"`
	Price     *domain.Money   `json:"price"`

	ReferencePrice *domain.Money `json:"referencePrice"`
	LastSalePrice  *domain.Money `json:"lastSalePrice"`

	Resale *resaleBody `json:"resale"`
}

// resaleBody は、自分の区画を売るための情報。
type resaleBody struct {
	AskingPrice  *domain.Money `json:"askingPrice"`
	BuybackPrice domain.Money  `json:"buybackPrice"`
	InProgress   bool          `json:"inProgress"`
}

// holdingsBody は、購入して持っている区画の数と上限。
type holdingsBody struct {
	Purchased int `json:"purchased"`
	Limit     int `json:"limit"`
}

func newParcelBody(p domain.Parcel, player domain.PlayerID) parcelBody {
	body := parcelBody{ID: p.ID, X: p.X, Y: p.Y, Terrain: p.Terrain, Ownership: "other"}
	switch p.Owner {
	case "":
		body.Ownership = "none"
	case player:
		body.Ownership = "mine"
	}
	if p.Use != "" {
		body.Use = &p.Use
	}
	if price, ok := p.PriceFor(player); ok {
		body.Price = &price
	}
	if p.ReferencePrice > 0 {
		body.ReferencePrice = &p.ReferencePrice
	}
	if p.LastSalePrice > 0 {
		body.LastSalePrice = &p.LastSalePrice
	}
	if err := p.CheckResale(player); err == nil || errors.Is(err, domain.ErrParcelInPurchase) {
		body.Resale = &resaleBody{BuybackPrice: domain.BuybackPrice, InProgress: p.InPurchase}
		if p.AskingPrice > 0 {
			body.Resale.AskingPrice = &p.AskingPrice
		}
	}
	return body
}

type purchaseBody struct {
	ID           domain.PurchaseID     `json:"id"`
	ParcelID     domain.ParcelID       `json:"parcelId"`
	Use          domain.LandUse        `json:"use"`
	Price        domain.Money          `json:"price"`
	Status       domain.PurchaseStatus `json:"status"`
	CancelReason *string               `json:"cancelReason"`
}

func newPurchaseBody(p domain.ParcelPurchase) purchaseBody {
	body := purchaseBody{ID: p.ID, ParcelID: p.Parcel, Use: p.Use, Price: p.Price, Status: p.Status}
	if p.CancelReason != "" {
		body.CancelReason = &p.CancelReason
	}
	return body
}

// NewHandler はLandサービスのルーティングを組み立てる。
func NewHandler(service *application.Service, database Pinger, authenticate Authenticate, logger *slog.Logger) http.Handler {
	mux := http.NewServeMux()
	registerHealth(mux, database, logger)

	mux.HandleFunc("GET /v1/parcels", requirePlayer(authenticate, logger, func(w http.ResponseWriter, r *http.Request, playerID string) {
		parcels, err := service.ListParcels(r.Context())
		if err != nil {
			writeInternalError(w, r, logger, err)
			return
		}
		body := make([]parcelBody, len(parcels))
		holdings := holdingsBody{Limit: domain.MaxHoldings}
		for i, p := range parcels {
			if p.Owner == domain.PlayerID(playerID) && !p.Starter {
				holdings.Purchased++
			}
			body[i] = newParcelBody(p, domain.PlayerID(playerID))
		}
		writeJSON(w, http.StatusOK, map[string]any{"parcels": body, "holdings": holdings})
	}))
	// onParcel は、区画のIDを確かめてからhandleを呼ぶ
	onParcel := func(handle func(w http.ResponseWriter, r *http.Request, player domain.PlayerID, parcel domain.ParcelID)) http.HandlerFunc {
		return requirePlayer(authenticate, logger, func(w http.ResponseWriter, r *http.Request, playerID string) {
			id, err := uuid.Parse(r.PathValue("id"))
			if err != nil {
				fail(w, r, logger, domain.ErrParcelNotFound)
				return
			}
			handle(w, r, domain.PlayerID(playerID), domain.ParcelID(id.String()))
		})
	}
	mux.HandleFunc("POST /v1/parcels/{id}/purchases", onParcel(func(w http.ResponseWriter, r *http.Request, player domain.PlayerID, parcel domain.ParcelID) {
		var body struct {
			Use   domain.LandUse `json:"use"`
			Price domain.Money   `json:"price"`
		}
		if !decode(w, r, &body) {
			return
		}
		key, ok := idempotencyKey(w, r)
		if !ok {
			return
		}
		purchase, err := service.PurchaseParcel(r.Context(), player, parcel, application.PurchaseRequest{Use: body.Use, Price: body.Price}, key)
		if err != nil {
			fail(w, r, logger, err)
			return
		}
		writeJSON(w, http.StatusAccepted, newPurchaseBody(purchase))
	}))
	mux.HandleFunc("POST /v1/parcels/{id}/buybacks", onParcel(func(w http.ResponseWriter, r *http.Request, player domain.PlayerID, parcel domain.ParcelID) {
		key, ok := idempotencyKey(w, r)
		if !ok {
			return
		}
		purchase, err := service.SellToOperator(r.Context(), player, parcel, key)
		if err != nil {
			fail(w, r, logger, err)
			return
		}
		writeJSON(w, http.StatusAccepted, newPurchaseBody(purchase))
	}))
	mux.HandleFunc("PUT /v1/parcels/{id}/asking-price", onParcel(func(w http.ResponseWriter, r *http.Request, player domain.PlayerID, id domain.ParcelID) {
		var body struct {
			Price domain.Money `json:"price"`
		}
		if !decode(w, r, &body) {
			return
		}
		parcel, err := service.OfferParcel(r.Context(), player, id, body.Price)
		if err != nil {
			fail(w, r, logger, err)
			return
		}
		writeJSON(w, http.StatusOK, newParcelBody(parcel, player))
	}))
	mux.HandleFunc("DELETE /v1/parcels/{id}/asking-price", onParcel(func(w http.ResponseWriter, r *http.Request, player domain.PlayerID, id domain.ParcelID) {
		parcel, err := service.WithdrawParcel(r.Context(), player, id)
		if err != nil {
			fail(w, r, logger, err)
			return
		}
		writeJSON(w, http.StatusOK, newParcelBody(parcel, player))
	}))
	mux.HandleFunc("GET /v1/purchases/{id}", requirePlayer(authenticate, logger, func(w http.ResponseWriter, r *http.Request, playerID string) {
		id, err := uuid.Parse(r.PathValue("id"))
		if err != nil {
			fail(w, r, logger, domain.ErrPurchaseNotFound)
			return
		}
		purchase, err := service.GetPurchase(r.Context(), domain.PlayerID(playerID), domain.PurchaseID(id.String()))
		if err != nil {
			fail(w, r, logger, err)
			return
		}
		writeJSON(w, http.StatusOK, newPurchaseBody(purchase))
	}))
	return mux
}

// idempotencyKey は、ヘッダーのキーを返す。なければエラーを書き込み、falseを返す。
func idempotencyKey(w http.ResponseWriter, r *http.Request) (string, bool) {
	key, err := uuid.Parse(r.Header.Get("Idempotency-Key"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "idempotency_key_required", "Idempotency-KeyヘッダーにUUIDを指定してください")
		return "", false
	}
	return key.String(), true
}

func fail(w http.ResponseWriter, r *http.Request, logger *slog.Logger, err error) {
	for _, known := range []struct {
		err           error
		status        int
		code, message string
	}{
		{domain.ErrParcelNotFound, http.StatusNotFound, "parcel_not_found", "区画が見つかりません"},
		{domain.ErrPurchaseNotFound, http.StatusNotFound, "purchase_not_found", "購入が見つかりません"},
		{domain.ErrUnknownLandUse, http.StatusUnprocessableEntity, "unknown_land_use", "その用途は選べません"},
		{domain.ErrParcelOwned, http.StatusConflict, "parcel_owned", "この区画は購入できません。所有者が売り出していません"},
		{domain.ErrNotForSale, http.StatusConflict, "parcel_not_for_sale", "この区画は販売していません"},
		{domain.ErrParcelInPurchase, http.StatusConflict, "parcel_in_purchase", "この区画は売買の手続き中です"},
		{domain.ErrPriceChanged, http.StatusConflict, "price_changed", "売り出し価格が変わりました。新しい価格を確認してください"},
		{domain.ErrTooManyParcels, http.StatusConflict, "parcel_limit_reached", "購入した区画は、1人10区画まで持てます"},
		{domain.ErrNotOwner, http.StatusForbidden, "not_owner", "自分の区画だけを売れます"},
		{domain.ErrNotSellable, http.StatusConflict, "parcel_not_sellable", "最初にもらった区画は売れません"},
		{domain.ErrInvalidPrice, http.StatusUnprocessableEntity, "invalid_price", "価格は1シード以上にしてください"},
		{application.ErrKeyReused, http.StatusUnprocessableEntity, "idempotency_key_reused", "同じIdempotency-Keyが別の内容で使われています"},
	} {
		if errors.Is(err, known.err) {
			writeError(w, known.status, known.code, known.message)
			return
		}
	}
	writeInternalError(w, r, logger, err)
}

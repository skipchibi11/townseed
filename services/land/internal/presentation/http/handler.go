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
		for i, p := range parcels {
			ownership := "other"
			switch p.Owner {
			case "":
				ownership = "none"
			case domain.PlayerID(playerID):
				ownership = "mine"
			}
			var price *domain.Money
			if p.CheckForSale() == nil {
				price = new(domain.ParcelPrice)
			}
			var use *domain.LandUse
			if p.Use != "" {
				use = &p.Use
			}
			body[i] = parcelBody{p.ID, p.X, p.Y, p.Terrain, ownership, use, price}
		}
		writeJSON(w, http.StatusOK, map[string]any{"parcels": body})
	}))
	mux.HandleFunc("POST /v1/parcels/{id}/purchases", requirePlayer(authenticate, logger, func(w http.ResponseWriter, r *http.Request, playerID string) {
		var body struct {
			Use domain.LandUse `json:"use"`
		}
		if !decode(w, r, &body) {
			return
		}
		key, err := uuid.Parse(r.Header.Get("Idempotency-Key"))
		if err != nil {
			writeError(w, http.StatusBadRequest, "idempotency_key_required", "Idempotency-KeyヘッダーにUUIDを指定してください")
			return
		}
		parcel, err := uuid.Parse(r.PathValue("id"))
		if err != nil {
			fail(w, r, logger, domain.ErrParcelNotFound)
			return
		}
		purchase, err := service.PurchaseParcel(r.Context(), domain.PlayerID(playerID), domain.ParcelID(parcel.String()), body.Use, key.String())
		if err != nil {
			fail(w, r, logger, err)
			return
		}
		writeJSON(w, http.StatusAccepted, newPurchaseBody(purchase))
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

func fail(w http.ResponseWriter, r *http.Request, logger *slog.Logger, err error) {
	for _, known := range []struct {
		err           error
		status        int
		code, message string
	}{
		{domain.ErrParcelNotFound, http.StatusNotFound, "parcel_not_found", "区画が見つかりません"},
		{domain.ErrPurchaseNotFound, http.StatusNotFound, "purchase_not_found", "購入が見つかりません"},
		{domain.ErrUnknownLandUse, http.StatusUnprocessableEntity, "unknown_land_use", "その用途は選べません"},
		{domain.ErrParcelOwned, http.StatusConflict, "parcel_owned", "この区画にはすでに所有者がいます"},
		{domain.ErrNotForSale, http.StatusConflict, "parcel_not_for_sale", "この区画は販売していません"},
		{domain.ErrParcelInPurchase, http.StatusConflict, "parcel_in_purchase", "この区画は購入の手続き中です"},
		{application.ErrKeyReused, http.StatusUnprocessableEntity, "idempotency_key_reused", "同じIdempotency-Keyが別の内容で使われています"},
	} {
		if errors.Is(err, known.err) {
			writeError(w, known.status, known.code, known.message)
			return
		}
	}
	writeInternalError(w, r, logger, err)
}

// Package httpapi はBuildingサービスのHTTP APIを提供する。契約は contracts/openapi/building.yaml。
package httpapi

import (
	"errors"
	"log/slog"
	"net/http"
	"uuid"

	"github.com/townseed/townseed/services/building/internal/application"
	"github.com/townseed/townseed/services/building/internal/domain"
)

type houseBody struct {
	ID           domain.HouseID     `json:"id"`
	ParcelID     domain.ParcelID    `json:"parcelId"`
	Price        domain.Money       `json:"price"`
	Status       domain.HouseStatus `json:"status"`
	CancelReason *string            `json:"cancelReason"`
	StartedAt    *domain.GameTime   `json:"startedAt"`
	CompletesAt  *domain.GameTime   `json:"completesAt"`
	Occupied     bool               `json:"occupied"`
}

func newHouseBody(state application.HouseState) houseBody {
	h := state.House
	body := houseBody{ID: h.ID, ParcelID: h.Parcel, Price: h.Price, Status: h.Status, Occupied: state.Occupied}
	if h.CancelReason != "" {
		body.CancelReason = &h.CancelReason
	}
	if h.CompletesAt > 0 {
		body.StartedAt, body.CompletesAt = &h.StartedAt, &h.CompletesAt
	}
	return body
}

type handler struct {
	service *application.Service
	logger  *slog.Logger
}

// NewHandler はBuildingサービスのルーティングを組み立てる。
func NewHandler(service *application.Service, database Pinger, authenticate Authenticate, logger *slog.Logger) http.Handler {
	h := handler{service, logger}
	mux := http.NewServeMux()
	registerHealth(mux, database, logger)
	mux.HandleFunc("GET /v1/houses", requirePlayer(authenticate, logger, h.listHouses))
	mux.HandleFunc("POST /v1/houses", requirePlayer(authenticate, logger, h.buildHouse))
	return mux
}

func (h handler) listHouses(w http.ResponseWriter, r *http.Request, playerID string) {
	states, err := h.service.ListHouses(r.Context(), domain.PlayerID(playerID))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	body := make([]houseBody, len(states))
	for i, state := range states {
		body[i] = newHouseBody(state)
	}
	seconds, rate := h.service.GameTime()
	writeJSON(w, http.StatusOK, map[string]any{
		"gameTime":          map[string]any{"seconds": seconds, "rate": rate},
		"price":             domain.HousePrice,
		"seconds":           h.service.ConstructionTime(),
		"rent":              domain.DailyRent,
		"residentsPerHouse": domain.ResidentsPerHouse,
		"houses":            body,
	})
}

func (h handler) buildHouse(w http.ResponseWriter, r *http.Request, playerID string) {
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
	house, err := h.service.Build(r.Context(), domain.PlayerID(playerID), domain.ParcelID(parcel.String()), key)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, newHouseBody(application.HouseState{House: house}))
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
		{domain.ErrParcelNotFound, http.StatusNotFound, "parcel_not_found", "区画が見つかりません"},
		{domain.ErrNotOwner, http.StatusForbidden, "not_owner", "自分の区画だけに建てられます"},
		{domain.ErrNotResidential, http.StatusConflict, "not_residential", "家は住宅地にだけ建てられます"},
		{domain.ErrInTransfer, http.StatusConflict, "parcel_in_transfer", "この区画は売買の手続き中です"},
		{domain.ErrHouseExists, http.StatusConflict, "house_exists", "この区画にはすでに家があります"},
		{application.ErrKeyReused, http.StatusUnprocessableEntity, "idempotency_key_reused", "同じIdempotency-Keyが別の内容で使われています"},
	} {
		if errors.Is(err, known.err) {
			writeError(w, known.status, known.code, known.message)
			return
		}
	}
	writeInternalError(w, r, h.logger, err)
}

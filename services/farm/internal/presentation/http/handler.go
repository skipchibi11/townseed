// Package httpapi はFarmサービスのHTTP APIを提供する。契約は contracts/openapi/farm.yaml。
package httpapi

import (
	"errors"
	"log/slog"
	"net/http"
	"uuid"

	"github.com/townseed/townseed/services/farm/internal/application"
	"github.com/townseed/townseed/services/farm/internal/domain"
)

type plantingBody struct {
	ID        domain.PlantingID     `json:"id"`
	Crop      domain.CropID         `json:"crop"`
	Status    domain.PlantingStatus `json:"status"`
	StartedAt *domain.GameTime      `json:"startedAt"`
	MaturesAt *domain.GameTime      `json:"maturesAt"`
}

type fieldBody struct {
	ID       domain.FieldID  `json:"id"`
	ParcelID domain.ParcelID `json:"parcelId"`
	Planting *plantingBody   `json:"planting"`
}

type cropBody struct {
	ID      domain.CropID   `json:"id"`
	Growth  domain.GameTime `json:"growthSeconds"`
	Produce int64           `json:"produce"`
	Seeds   int64           `json:"seeds"`
}

func newPlantingBody(p domain.Planting) *plantingBody {
	body := &plantingBody{ID: p.ID, Crop: p.Crop, Status: p.Status}
	if p.MaturesAt > 0 {
		body.StartedAt, body.MaturesAt = &p.StartedAt, &p.MaturesAt
	}
	return body
}

func newFieldBody(f domain.Field) fieldBody {
	body := fieldBody{ID: f.ID, ParcelID: f.Parcel}
	if f.Current != nil {
		body.Planting = newPlantingBody(*f.Current)
	}
	return body
}

type handler struct {
	service *application.Service
	logger  *slog.Logger
}

// NewHandler はFarmサービスのルーティングを組み立てる。
func NewHandler(service *application.Service, database Pinger, authenticate Authenticate, logger *slog.Logger) http.Handler {
	h := handler{service, logger}
	mux := http.NewServeMux()
	registerHealth(mux, database, logger)
	for pattern, handle := range map[string]playerHandler{
		"GET /v1/crops":                   h.listCrops,
		"GET /v1/fields":                  h.listFields,
		"POST /v1/fields":                 h.createField,
		"POST /v1/fields/{id}/plantings":  h.requestPlanting,
		"POST /v1/plantings/{id}/harvest": h.harvest,
	} {
		mux.HandleFunc(pattern, requirePlayer(authenticate, logger, handle))
	}
	return mux
}

func (h handler) listCrops(w http.ResponseWriter, _ *http.Request, _ string) {
	crops := domain.Crops()
	body := make([]cropBody, len(crops))
	for i, c := range crops {
		body[i] = cropBody{ID: c.ID, Growth: h.service.Growth(c), Produce: c.Produce, Seeds: c.Seeds}
	}
	writeJSON(w, http.StatusOK, map[string]any{"crops": body})
}

func (h handler) listFields(w http.ResponseWriter, r *http.Request, playerID string) {
	fields, err := h.service.ListFields(r.Context(), domain.PlayerID(playerID))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	body := make([]fieldBody, len(fields))
	for i, f := range fields {
		body[i] = newFieldBody(f)
	}
	seconds, rate := h.service.GameTime()
	writeJSON(w, http.StatusOK, map[string]any{
		"gameTime": map[string]any{"seconds": seconds, "rate": rate},
		"fields":   body,
	})
}

func (h handler) createField(w http.ResponseWriter, r *http.Request, playerID string) {
	var body struct {
		ParcelID string `json:"parcelId"`
	}
	if !decode(w, r, &body) {
		return
	}
	parcel, err := uuid.Parse(body.ParcelID)
	if err != nil {
		h.fail(w, r, domain.ErrParcelNotFound)
		return
	}
	field, created, err := h.service.CreateField(r.Context(), domain.PlayerID(playerID), domain.ParcelID(parcel.String()))
	switch {
	case err != nil:
		h.fail(w, r, err)
	case created:
		writeJSON(w, http.StatusCreated, newFieldBody(field))
	default:
		writeJSON(w, http.StatusOK, newFieldBody(field))
	}
}

func (h handler) requestPlanting(w http.ResponseWriter, r *http.Request, playerID string) {
	var body struct {
		Crop domain.CropID `json:"crop"`
	}
	if !decode(w, r, &body) {
		return
	}
	key, err := uuid.Parse(r.Header.Get("Idempotency-Key"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "idempotency_key_required", "Idempotency-KeyヘッダーにUUIDを指定してください")
		return
	}
	field, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		h.fail(w, r, domain.ErrFieldNotFound)
		return
	}
	planting, err := h.service.RequestPlanting(r.Context(), domain.PlayerID(playerID), domain.FieldID(field.String()), body.Crop, key.String())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, newPlantingBody(planting))
}

func (h handler) harvest(w http.ResponseWriter, r *http.Request, playerID string) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		h.fail(w, r, domain.ErrPlantingNotFound)
		return
	}
	planting, err := h.service.Harvest(r.Context(), domain.PlayerID(playerID), domain.PlantingID(id.String()))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, newPlantingBody(planting))
}

func (h handler) fail(w http.ResponseWriter, r *http.Request, err error) {
	for _, known := range []struct {
		err           error
		status        int
		code, message string
	}{
		{domain.ErrUnknownCrop, http.StatusUnprocessableEntity, "unknown_crop", "その作物は栽培できません"},
		{domain.ErrParcelNotFound, http.StatusNotFound, "parcel_not_found", "区画が見つかりません"},
		{domain.ErrFieldNotFound, http.StatusNotFound, "field_not_found", "畑が見つかりません"},
		{domain.ErrPlantingNotFound, http.StatusNotFound, "planting_not_found", "栽培が見つかりません"},
		{domain.ErrNotCultivator, http.StatusForbidden, "not_cultivator", "この区画では栽培できません"},
		{domain.ErrNotFarmland, http.StatusConflict, "not_farmland", "商工業地には畑を作れません"},
		{domain.ErrInTransfer, http.StatusConflict, "parcel_in_transfer", "この区画は売買の手続き中です"},
		{domain.ErrFieldOccupied, http.StatusConflict, "field_occupied", "この畑ではすでに栽培しています"},
		{domain.ErrNotMature, http.StatusConflict, "not_mature", "まだ収穫できません"},
		{application.ErrKeyReused, http.StatusUnprocessableEntity, "idempotency_key_reused", "同じIdempotency-Keyが別の内容で使われています"},
	} {
		if errors.Is(err, known.err) {
			writeError(w, known.status, known.code, known.message)
			return
		}
	}
	writeInternalError(w, r, h.logger, err)
}

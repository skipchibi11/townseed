// Package httpapi はProductionサービスのHTTP APIを提供する。契約は contracts/openapi/production.yaml。
package httpapi

import (
	"errors"
	"log/slog"
	"net/http"
	"uuid"

	"github.com/townseed/townseed/services/production/internal/application"
	"github.com/townseed/townseed/services/production/internal/domain"
)

type ingredientBody struct {
	Item     domain.ItemID `json:"item"`
	Quantity int64         `json:"quantity"`
}

type recipeBody struct {
	ID          domain.ItemID    `json:"id"`
	Ingredients []ingredientBody `json:"ingredients"`
	Output      int64            `json:"output"`
	Duration    domain.GameTime  `json:"seconds"`
}

type workshopBody struct {
	ID           domain.WorkshopID     `json:"id"`
	ParcelID     domain.ParcelID       `json:"parcelId"`
	Price        domain.Money          `json:"price"`
	Status       domain.WorkshopStatus `json:"status"`
	CancelReason *string               `json:"cancelReason"`
	Run          *runBody              `json:"run"`
}

type runBody struct {
	ID           domain.RunID      `json:"id"`
	WorkshopID   domain.WorkshopID `json:"workshopId"`
	Recipe       domain.ItemID     `json:"recipe"`
	Batches      int64             `json:"batches"`
	Output       int64             `json:"output"`
	Status       domain.RunStatus  `json:"status"`
	RejectReason *string           `json:"rejectReason"`
	StartedAt    *domain.GameTime  `json:"startedAt"`
	CompletesAt  *domain.GameTime  `json:"completesAt"`
}

func optional(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

func newWorkshopBody(w domain.Workshop, run *domain.Run) workshopBody {
	body := workshopBody{ID: w.ID, ParcelID: w.Parcel, Price: w.Price, Status: w.Status, CancelReason: optional(w.CancelReason)}
	if run != nil {
		body.Run = newRunBody(*run)
	}
	return body
}

func newRunBody(r domain.Run) *runBody {
	body := &runBody{ID: r.ID, WorkshopID: r.Workshop, Recipe: r.Recipe, Batches: r.Batches, Output: r.Output,
		Status: r.Status, RejectReason: optional(r.RejectReason)}
	if r.CompletesAt > 0 {
		body.StartedAt, body.CompletesAt = &r.StartedAt, &r.CompletesAt
	}
	return body
}

type handler struct {
	service *application.Service
	logger  *slog.Logger
}

// NewHandler はProductionサービスのルーティングを組み立てる。
func NewHandler(service *application.Service, database Pinger, authenticate Authenticate, logger *slog.Logger) http.Handler {
	h := handler{service, logger}
	mux := http.NewServeMux()
	registerHealth(mux, database, logger)
	for pattern, handle := range map[string]playerHandler{
		"GET /v1/recipes":              h.listRecipes,
		"GET /v1/workshops":            h.listWorkshops,
		"POST /v1/workshops":           h.installWorkshop,
		"POST /v1/workshops/{id}/runs": h.startRun,
		"GET /v1/runs/{id}":            h.getRun,
	} {
		mux.HandleFunc(pattern, requirePlayer(authenticate, logger, handle))
	}
	return mux
}

func (h handler) listRecipes(w http.ResponseWriter, _ *http.Request, _ string) {
	recipes := domain.Recipes()
	body := make([]recipeBody, len(recipes))
	for i, recipe := range recipes {
		body[i] = recipeBody{ID: recipe.Item, Output: recipe.Output, Duration: recipe.Duration}
		for _, ingredient := range recipe.Ingredients {
			body[i].Ingredients = append(body[i].Ingredients, ingredientBody(ingredient))
		}
	}
	var maxSeconds *domain.GameTime
	if limit := h.service.MaxWork(); limit > 0 {
		maxSeconds = &limit
	}
	writeJSON(w, http.StatusOK, map[string]any{"recipes": body, "maxSeconds": maxSeconds})
}

func (h handler) listWorkshops(w http.ResponseWriter, r *http.Request, playerID string) {
	states, err := h.service.ListWorkshops(r.Context(), domain.PlayerID(playerID))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	body := make([]workshopBody, len(states))
	for i, state := range states {
		body[i] = newWorkshopBody(state.Workshop, state.Run)
	}
	seconds, rate := h.service.GameTime()
	writeJSON(w, http.StatusOK, map[string]any{
		"gameTime":  map[string]any{"seconds": seconds, "rate": rate},
		"price":     domain.WorkshopPrice,
		"workshops": body,
	})
}

func (h handler) installWorkshop(w http.ResponseWriter, r *http.Request, playerID string) {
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
	workshop, err := h.service.InstallWorkshop(r.Context(), domain.PlayerID(playerID), domain.ParcelID(parcel.String()), key)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, newWorkshopBody(workshop, nil))
}

func (h handler) startRun(w http.ResponseWriter, r *http.Request, playerID string) {
	var body struct {
		Recipe  domain.ItemID `json:"recipe"`
		Batches int64         `json:"batches"`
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
		h.fail(w, r, domain.ErrWorkshopNotFound)
		return
	}
	run, err := h.service.StartRun(r.Context(), domain.PlayerID(playerID), domain.WorkshopID(id.String()), body.Recipe, body.Batches, key)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, newRunBody(run))
}

func (h handler) getRun(w http.ResponseWriter, r *http.Request, playerID string) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		h.fail(w, r, domain.ErrRunNotFound)
		return
	}
	run, err := h.service.GetRun(r.Context(), domain.PlayerID(playerID), domain.RunID(id.String()))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, newRunBody(run))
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
		{domain.ErrUnknownRecipe, http.StatusUnprocessableEntity, "unknown_recipe", "その加工品は作れません"},
		{domain.ErrInvalidBatches, http.StatusUnprocessableEntity, "invalid_batches", "1〜10回分で指定してください"},
		{domain.ErrParcelNotFound, http.StatusNotFound, "parcel_not_found", "区画が見つかりません"},
		{domain.ErrWorkshopNotFound, http.StatusNotFound, "workshop_not_found", "加工場が見つかりません"},
		{domain.ErrRunNotFound, http.StatusNotFound, "run_not_found", "製造が見つかりません"},
		{domain.ErrNotOwner, http.StatusForbidden, "not_owner", "自分の区画と加工場だけを使えます"},
		{domain.ErrNotBusiness, http.StatusConflict, "not_business", "加工場は商工業地にだけ設置できます"},
		{domain.ErrInTransfer, http.StatusConflict, "parcel_in_transfer", "この区画は売買の手続き中です"},
		{domain.ErrWorkshopExists, http.StatusConflict, "workshop_exists", "この区画にはすでに加工場があります"},
		{domain.ErrWorkshopNotReady, http.StatusConflict, "workshop_not_ready", "この加工場はまだ使えません"},
		{domain.ErrWorkshopBusy, http.StatusConflict, "workshop_busy", "この加工場ではすでに製造しています"},
		{application.ErrKeyReused, http.StatusUnprocessableEntity, "idempotency_key_reused", "同じIdempotency-Keyが別の内容で使われています"},
	} {
		if errors.Is(err, known.err) {
			writeError(w, known.status, known.code, known.message)
			return
		}
	}
	writeInternalError(w, r, h.logger, err)
}

// Package httpapi はTownサービスのHTTP APIを提供する。契約は contracts/openapi/town.yaml。
package httpapi

import (
	"log/slog"
	"net/http"

	"github.com/townseed/townseed/services/town/internal/application"
)

type landscapeBody struct {
	Stage  int    `json:"stage"`
	NextAt *int64 `json:"nextAt"`
}

type fieldBody struct {
	ParcelID  string  `json:"parcelId"`
	Crop      *string `json:"crop"`
	StartedAt *int64  `json:"startedAt"`
	MaturesAt *int64  `json:"maturesAt"`
}

type workshopBody struct {
	ParcelID string `json:"parcelId"`
	Working  bool   `json:"working"`
}

type shopBody struct {
	ParcelID string `json:"parcelId"`
	Stocked  bool   `json:"stocked"`
	Visits   int64  `json:"visits"`
}

type houseBody struct {
	ParcelID  string `json:"parcelId"`
	Completed bool   `json:"completed"`
}

// NewHandler はTownサービスのルーティングを組み立てる。
func NewHandler(service *application.Service, database Pinger, authenticate Authenticate, logger *slog.Logger) http.Handler {
	mux := http.NewServeMux()
	registerHealth(mux, database, logger)
	mux.HandleFunc("GET /v1/scenery", requirePlayer(authenticate, logger, func(w http.ResponseWriter, r *http.Request, _ string) {
		scenery, err := service.Scenery(r.Context())
		if err != nil {
			writeInternalError(w, r, logger, err)
			return
		}
		landscape := landscapeBody{Stage: scenery.Landscape().Stage}
		if next := scenery.Landscape().NextAt; next > 0 {
			landscape.NextAt = &next
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"landscape": landscape,
			"fields": convert(scenery.Fields, func(f application.Field) fieldBody {
				return fieldBody{f.Parcel, f.Crop, f.StartedAt, f.MaturesAt}
			}),
			"workshops": convert(scenery.Workshops, func(w application.Workshop) workshopBody { return workshopBody{w.Parcel, w.Working} }),
			"shops":     convert(scenery.Shops, func(s application.Shop) shopBody { return shopBody{s.Parcel, s.Stocked, s.Visits} }),
			"houses":    convert(scenery.Houses, func(h application.House) houseBody { return houseBody{h.Parcel, h.Completed} }),
		})
	}))
	return mux
}

func convert[T, U any](items []T, fn func(T) U) []U {
	converted := make([]U, len(items))
	for i, item := range items {
		converted[i] = fn(item)
	}
	return converted
}

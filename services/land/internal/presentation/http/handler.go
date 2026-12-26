// Package httpapi はLandサービスのHTTP APIを提供する。契約は contracts/openapi/land.yaml。
package httpapi

import (
	"log/slog"
	"net/http"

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
			body[i] = parcelBody{p.ID, p.X, p.Y, p.Terrain, ownership}
		}
		writeJSON(w, http.StatusOK, map[string]any{"parcels": body})
	}))
	return mux
}

// Package httpapi はPopulationサービスのHTTP APIを提供する。契約は contracts/openapi/population.yaml。
package httpapi

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/townseed/townseed/services/population/internal/application"
	"github.com/townseed/townseed/services/population/internal/domain"
)

type demandBody struct {
	Item     domain.ItemID `json:"item"`
	Quantity int64         `json:"quantity"`
}

type populationBody struct {
	Population   int64        `json:"population"`
	Limit        int64        `json:"limit"`
	Satisfaction *int64       `json:"satisfaction"`
	Demands      []demandBody `json:"demands"`
}

// NewHandler はPopulationサービスのルーティングを組み立てる。
func NewHandler(service *application.Service, database Pinger, authenticate Authenticate, logger *slog.Logger) http.Handler {
	mux := http.NewServeMux()
	registerHealth(mux, database, logger)
	mux.HandleFunc("GET /v1/population", requirePlayer(authenticate, logger, func(w http.ResponseWriter, r *http.Request, _ string) {
		summary, err := service.Summary(r.Context())
		if errors.Is(err, application.ErrNotStarted) {
			writeError(w, http.StatusServiceUnavailable, "not_started", "人口の記録を準備しています")
			return
		}
		if err != nil {
			writeInternalError(w, r, logger, err)
			return
		}
		body := populationBody{summary.Today.Population, summary.Limit, summary.Satisfaction, []demandBody{}}
		for _, demand := range summary.Today.Demands() {
			body.Demands = append(body.Demands, demandBody(demand))
		}
		writeJSON(w, http.StatusOK, body)
	}))
	return mux
}

// Package httpapi はInventoryサービスのHTTP APIを提供する。契約は contracts/openapi/inventory.yaml。
package httpapi

import (
	"log/slog"
	"net/http"

	"github.com/townseed/townseed/services/inventory/internal/application"
	"github.com/townseed/townseed/services/inventory/internal/domain"
)

type stockBody struct {
	Item      domain.ItemID `json:"item"`
	OnHand    int64         `json:"onHand"`
	Reserved  int64         `json:"reserved"`
	Available int64         `json:"available"`
}

// NewHandler はInventoryサービスのルーティングを組み立てる。
func NewHandler(service *application.Service, database Pinger, authenticate Authenticate, logger *slog.Logger) http.Handler {
	mux := http.NewServeMux()
	registerHealth(mux, database, logger)

	mux.HandleFunc("GET /v1/stocks", requirePlayer(authenticate, logger, func(w http.ResponseWriter, r *http.Request, playerID string) {
		stocks, err := service.ListStocks(r.Context(), domain.PlayerID(playerID))
		if err != nil {
			writeInternalError(w, r, logger, err)
			return
		}
		body := make([]stockBody, len(stocks))
		for i, s := range stocks {
			body[i] = stockBody{s.Item, s.OnHand, s.Reserved, s.Available()}
		}
		writeJSON(w, http.StatusOK, map[string]any{"stocks": body})
	}))
	return mux
}

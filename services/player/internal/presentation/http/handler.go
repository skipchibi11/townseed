// Package httpapi はPlayerサービスのHTTP APIを提供する。契約は contracts/openapi/player.yaml。
package httpapi

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/townseed/townseed/services/player/internal/application"
	"github.com/townseed/townseed/services/player/internal/domain"
)

type playerBody struct {
	ID          domain.PlayerID `json:"id"`
	DisplayName string          `json:"displayName"`
}

// NewHandler はPlayerサービスのルーティングを組み立てる。
func NewHandler(service *application.Service, database Pinger, authenticate Authenticate, logger *slog.Logger) http.Handler {
	mux := http.NewServeMux()
	registerHealth(mux, database, logger)

	mux.HandleFunc("GET /v1/players/me", requirePlayer(authenticate, logger, func(w http.ResponseWriter, r *http.Request, playerID string) {
		player, err := service.FindPlayer(r.Context(), domain.PlayerID(playerID))
		switch {
		case err != nil:
			writeInternalError(w, r, logger, err)
		case player == nil:
			writeError(w, http.StatusNotFound, "not_registered", "プレイヤー登録が必要です")
		default:
			writeJSON(w, http.StatusOK, playerBody{player.ID, player.DisplayName})
		}
	}))

	mux.HandleFunc("POST /v1/players", requirePlayer(authenticate, logger, func(w http.ResponseWriter, r *http.Request, playerID string) {
		var body struct {
			DisplayName string `json:"displayName"`
		}
		if !decode(w, r, &body) {
			return
		}
		player, created, err := service.Register(r.Context(), domain.PlayerID(playerID), body.DisplayName)
		switch {
		case errors.Is(err, domain.ErrInvalidDisplayName):
			writeError(w, http.StatusUnprocessableEntity, "invalid_display_name", "表示名は1〜20文字で入力してください")
		case errors.Is(err, domain.ErrTownFull):
			writeError(w, http.StatusConflict, "town_full", "街が満員のため登録できません")
		case err != nil:
			writeInternalError(w, r, logger, err)
		case created:
			writeJSON(w, http.StatusCreated, playerBody{player.ID, player.DisplayName})
		default:
			writeJSON(w, http.StatusOK, playerBody{player.ID, player.DisplayName})
		}
	}))
	return mux
}

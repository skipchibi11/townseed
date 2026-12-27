// Package httpapi はWalletサービスのHTTP APIを提供する。契約は contracts/openapi/wallet.yaml。
package httpapi

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/townseed/townseed/services/wallet/internal/application"
	"github.com/townseed/townseed/services/wallet/internal/domain"
)

type accountBody struct {
	Balance   domain.Money `json:"balance"`
	Held      domain.Money `json:"held"`
	Available domain.Money `json:"available"`
}

type transactionBody struct {
	ID         int64        `json:"id"`
	Amount     domain.Money `json:"amount"`
	Reason     string       `json:"reason"`
	OccurredAt time.Time    `json:"occurredAt"`
}

// NewHandler はWalletサービスのルーティングを組み立てる。
func NewHandler(service *application.Service, database Pinger, authenticate Authenticate, logger *slog.Logger) http.Handler {
	mux := http.NewServeMux()
	registerHealth(mux, database, logger)

	mux.HandleFunc("GET /v1/account", requirePlayer(authenticate, logger, func(w http.ResponseWriter, r *http.Request, playerID string) {
		account, err := service.GetAccount(r.Context(), domain.PlayerID(playerID))
		if errors.Is(err, application.ErrAccountNotFound) {
			writeError(w, http.StatusNotFound, "account_not_found", "口座を準備しています")
			return
		}
		if err != nil {
			writeInternalError(w, r, logger, err)
			return
		}
		writeJSON(w, http.StatusOK, accountBody{account.Balance, account.Held, account.Available()})
	}))
	mux.HandleFunc("GET /v1/account/transactions", requirePlayer(authenticate, logger, func(w http.ResponseWriter, r *http.Request, playerID string) {
		var before int64
		if query := r.URL.Query(); query.Has("before") {
			var err error
			if before, err = strconv.ParseInt(query.Get("before"), 10, 64); err != nil || before < 1 {
				writeError(w, http.StatusBadRequest, "invalid_request", "beforeは1以上の整数で指定してください")
				return
			}
		}
		transactions, next, err := service.ListTransactions(r.Context(), domain.PlayerID(playerID), before)
		if err != nil {
			writeInternalError(w, r, logger, err)
			return
		}
		body := make([]transactionBody, len(transactions))
		for i, t := range transactions {
			body[i] = transactionBody{t.ID, t.Amount, t.Reason, t.OccurredAt.UTC()}
		}
		var nextBefore *int64
		if next > 0 {
			nextBefore = &next
		}
		writeJSON(w, http.StatusOK, map[string]any{"transactions": body, "nextBefore": nextBefore})
	}))
	return mux
}

package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"
	"uuid"

	"github.com/coreos/go-oidc/v3/oidc"

	"github.com/townseed/townseed/services/production/internal/application"
)

// Authenticate はトークンを検証し、操作者のプレイヤーIDを返す。
type Authenticate func(ctx context.Context, token string) (string, error)

// NewTokenVerifier は、IdPの公開鍵でJWTの署名、発行者、対象者、期限を検証する。
func NewTokenVerifier(issuer, audience, jwksURL string) Authenticate {
	ctx := oidc.ClientContext(context.Background(), &http.Client{Timeout: 5 * time.Second})
	verifier := oidc.NewVerifier(issuer, oidc.NewRemoteKeySet(ctx, jwksURL), &oidc.Config{
		ClientID:             audience,
		SupportedSigningAlgs: []string{oidc.RS256},
	})
	return func(ctx context.Context, token string) (string, error) {
		verified, err := verifier.Verify(ctx, token)
		if err != nil {
			return "", err
		}
		if verified.Subject == "" || len(verified.Subject) > 128 {
			return "", errors.New("token subject is invalid")
		}
		return verified.Subject, nil
	}
}

type playerHandler func(w http.ResponseWriter, r *http.Request, playerID string)

// requirePlayer は、有効なトークンを持つリクエストだけをnextに渡す。
func requirePlayer(authenticate Authenticate, logger *slog.Logger, next playerHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		scheme, token, _ := strings.Cut(r.Header.Get("Authorization"), " ")
		if !strings.EqualFold(scheme, "Bearer") || token == "" {
			w.Header().Set("WWW-Authenticate", "Bearer")
			writeError(w, http.StatusUnauthorized, "unauthenticated", "ログインが必要です")
			return
		}
		playerID, err := authenticate(r.Context(), token)
		if err != nil {
			logger.InfoContext(r.Context(), "token rejected", "error", err)
			w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token"`)
			writeError(w, http.StatusUnauthorized, "unauthenticated", "ログインの有効期限が切れています")
			return
		}
		correlationID := uuid.NewV7().String()
		w.Header().Set("X-Correlation-Id", correlationID)
		next(w, r.WithContext(application.WithCorrelationID(r.Context(), correlationID)), playerID)
	}
}

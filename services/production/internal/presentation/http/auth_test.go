package httpapi

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"math/big"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func sign(t *testing.T, key *rsa.PrivateKey, claims map[string]any) string {
	t.Helper()
	body, err := json.Marshal(claims)
	if err != nil {
		t.Fatal(err)
	}
	encode := base64.RawURLEncoding.EncodeToString
	input := encode([]byte(`{"alg":"RS256","kid":"test"}`)) + "." + encode(body)
	digest := sha256.Sum256([]byte(input))
	signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	return input + "." + encode(signature)
}

func newKey(t *testing.T) *rsa.PrivateKey {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func TestRequirePlayer(t *testing.T) {
	key, otherKey := newKey(t), newKey(t)
	jwks := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		encode := base64.RawURLEncoding.EncodeToString
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{
			"kty": "RSA", "alg": "RS256", "use": "sig", "kid": "test",
			"n": encode(key.N.Bytes()), "e": encode(big.NewInt(int64(key.E)).Bytes()),
		}}})
	}))
	defer jwks.Close()

	claims := func(change func(map[string]any)) map[string]any {
		c := map[string]any{"iss": "https://idp.test", "aud": "townseed", "sub": "alice", "exp": time.Now().Add(time.Hour).Unix()}
		change(c)
		return c
	}
	unsigned := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none"}`)) + "." +
		base64.RawURLEncoding.EncodeToString([]byte(`{"iss":"https://idp.test","aud":"townseed","sub":"alice","exp":9999999999}`)) + "."

	tests := []struct {
		name          string
		authorization string
		want          int
	}{
		{"有効なトークン", "Bearer " + sign(t, key, claims(func(map[string]any) {})), http.StatusOK},
		{"ヘッダーなし", "", http.StatusUnauthorized},
		{"別の鍵の署名", "Bearer " + sign(t, otherKey, claims(func(map[string]any) {})), http.StatusUnauthorized},
		{"署名なし", "Bearer " + unsigned, http.StatusUnauthorized},
		{"期限切れ", "Bearer " + sign(t, key, claims(func(c map[string]any) { c["exp"] = time.Now().Add(-time.Hour).Unix() })), http.StatusUnauthorized},
		{"別の発行者", "Bearer " + sign(t, key, claims(func(c map[string]any) { c["iss"] = "https://evil.test" })), http.StatusUnauthorized},
		{"別の対象者", "Bearer " + sign(t, key, claims(func(c map[string]any) { c["aud"] = "other" })), http.StatusUnauthorized},
		{"利用者IDなし", "Bearer " + sign(t, key, claims(func(c map[string]any) { delete(c, "sub") })), http.StatusUnauthorized},
	}
	authenticate := NewTokenVerifier("https://idp.test", "townseed", jwks.URL)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ""
			handler := requirePlayer(authenticate, slog.New(slog.DiscardHandler), func(_ http.ResponseWriter, _ *http.Request, playerID string) { got = playerID })
			request := httptest.NewRequest("GET", "/", nil)
			request.Header.Set("Authorization", tt.authorization)
			recorder := httptest.NewRecorder()
			handler(recorder, request)
			if recorder.Code != tt.want {
				t.Fatalf("status = %d, want %d", recorder.Code, tt.want)
			}
			if (got == "alice") != (tt.want == http.StatusOK) {
				t.Fatalf("player = %q with status %d", got, recorder.Code)
			}
		})
	}
}

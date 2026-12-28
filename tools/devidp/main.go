// Command devidp は、ローカル開発で外部IdPの代わりをする。
// 名前だけで誰にでもトークンを発行するため、公開環境で動かしてはならない。
package main

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"log"
	"math/big"
	"net/http"
	"os"
	"regexp"
	"time"
)

var validName = regexp.MustCompile(`^[a-z0-9-]{1,32}$`)

func main() {
	issuer, audience := os.Getenv("AUTH_ISSUER"), os.Getenv("AUTH_AUDIENCE")
	if issuer == "" || audience == "" {
		log.Fatal("AUTH_ISSUER and AUTH_AUDIENCE are required")
	}
	// 鍵は起動のたびに作り、保存しない
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		log.Fatal(err)
	}
	keyID := encode(sum(key.N.Bytes())[:8])

	http.HandleFunc("GET /jwks", func(w http.ResponseWriter, _ *http.Request) {
		respond(w, map[string]any{"keys": []map[string]string{{
			"kty": "RSA", "alg": "RS256", "use": "sig", "kid": keyID,
			"n": encode(key.N.Bytes()), "e": encode(big.NewInt(int64(key.E)).Bytes()),
		}}})
	})
	http.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Name string `json:"name"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&body); err != nil || !validName.MatchString(body.Name) {
			http.Error(w, "name must match "+validName.String(), http.StatusBadRequest)
			return
		}
		header, _ := json.Marshal(map[string]string{"alg": "RS256", "typ": "JWT", "kid": keyID})
		now := time.Now()
		claims, _ := json.Marshal(map[string]any{
			"iss": issuer, "aud": audience, "sub": "dev-" + body.Name,
			"iat": now.Unix(), "exp": now.Add(12 * time.Hour).Unix(),
		})
		input := encode(header) + "." + encode(claims)
		signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum([]byte(input)))
		if err != nil {
			http.Error(w, "signing failed", http.StatusInternalServerError)
			return
		}
		log.Printf("token issued: name=%s agent=%q", body.Name, r.UserAgent()) // トークン自体は記録しない
		respond(w, map[string]string{"token": input + "." + encode(signature)})
	})
	server := &http.Server{Addr: ":8080", ReadHeaderTimeout: 5 * time.Second}
	log.Print("development IdP started; never expose this server")
	log.Fatal(server.ListenAndServe())
}

func encode(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func sum(b []byte) []byte {
	digest := sha256.Sum256(b)
	return digest[:]
}

func respond(w http.ResponseWriter, body any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(body)
}

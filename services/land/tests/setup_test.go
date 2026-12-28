//go:build integration

// Package tests は、実際のPostgreSQLを使ってLandサービスを検証する。
package tests

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/townseed/townseed/services/land/internal/infrastructure/persistence"
)

// openDatabase はテスト専用のデータベースを最新の構造にし、データを空にする。
func openDatabase(t *testing.T, tables string) *pgxpool.Pool {
	t.Helper()
	pool, err := persistence.Open(t.Context(), databaseURL(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := persistence.Migrate(t.Context(), pool); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), "TRUNCATE "+tables); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(tables, "starter_grants") { // 広がった街を、最初の広さに戻す
		if _, err := pool.Exec(t.Context(), `TRUNCATE reference_prices, facilities; UPDATE landscape SET stage = 1, version = 0;
			DELETE FROM parcels WHERE y >= 16; UPDATE town SET expansions = 0, priced_date = -1`); err != nil {
			t.Fatal(err)
		}
	}
	return pool
}

func databaseURL(t *testing.T) string {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if !strings.Contains(url, "/land_test?") {
		t.Fatal("TEST_DATABASE_URL must point to the land_test database")
	}
	return url
}

// authenticate はトークンの文字列をそのままプレイヤーIDとして扱う。
func authenticate(_ context.Context, token string) (string, error) { return token, nil }

// call はplayerとしてAPIを呼び、ステータスと本文を返す。
func call(t *testing.T, handler http.Handler, player, method, path, body string, headers ...string) (int, map[string]any) {
	t.Helper()
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.Header.Set("Authorization", "Bearer "+player)
	for i := 0; i < len(headers); i += 2 {
		request.Header.Set(headers[i], headers[i+1])
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	var decoded map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &decoded); err != nil {
		t.Errorf("%s %s returned invalid JSON: %q", method, path, recorder.Body)
	}
	return recorder.Code, decoded
}

func count(t *testing.T, pool *pgxpool.Pool, query string, args ...any) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(t.Context(), query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// サービスのロールは、ほかのサービスのデータベースに接続できてはならない。
func TestCannotConnectToOtherServices(t *testing.T) {
	for _, database := range []string{"postgres", "player", "land", "inventory", "farm", "wallet", "market", "production", "shop", "town", "population", "building"} {
		if database == "land" {
			continue
		}
		config, err := pgx.ParseConfig(databaseURL(t))
		if err != nil {
			t.Fatal("TEST_DATABASE_URL is invalid")
		}
		config.Database = database
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		conn, err := pgx.ConnectConfig(ctx, config)
		cancel()
		if err == nil {
			conn.Close(t.Context())
			t.Errorf("connected to %s", database)
		} else if !strings.Contains(err.Error(), "42501") {
			t.Errorf("%s: want permission denied (42501), got %v", database, err)
		}
	}
}

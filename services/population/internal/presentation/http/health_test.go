package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
)

type stubDatabase struct{ err error }

func (s stubDatabase) Ping(context.Context) error { return s.err }

func TestHealth(t *testing.T) {
	down := errors.New("connection refused")
	tests := []struct {
		name     string
		path     string
		database error
		want     int
	}{
		{"DB停止中もlivezは成功する", "/livez", down, http.StatusOK},
		{"DBに到達できればreadyzは成功する", "/readyz", nil, http.StatusOK},
		{"DBに到達できなければreadyzは503を返す", "/readyz", down, http.StatusServiceUnavailable},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mux := http.NewServeMux()
			registerHealth(mux, stubDatabase{tt.database}, slog.New(slog.DiscardHandler))
			recorder := httptest.NewRecorder()
			mux.ServeHTTP(recorder, httptest.NewRequest("GET", tt.path, nil))
			if recorder.Code != tt.want {
				t.Errorf("status = %d, want %d", recorder.Code, tt.want)
			}
		})
	}
}

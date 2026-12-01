package http

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"business-management/internal/config"
)

func TestLiveEndpoint(t *testing.T) {
	cfg := config.Config{CORSAllowedOrigins: []string{"http://localhost:3000"}}
	handler := NewHandler(cfg, slog.New(slog.NewTextHandler(discardWriter{}, nil)), nil)

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/health/live", nil)
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusOK)
	}
	if recorder.Header().Get("X-Request-ID") == "" {
		t.Fatal("expected X-Request-ID header")
	}
	if got := recorder.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q, want nosniff", got)
	}
}

type discardWriter struct{}

func (discardWriter) Write(p []byte) (int, error) { return len(p), nil }

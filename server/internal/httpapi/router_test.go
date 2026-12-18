package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"taktertinggal/server/internal/config"
)

type fakePinger struct{ err error }

func (f fakePinger) Ping(context.Context) error { return f.err }

func TestHealth(t *testing.T) {
	tests := []struct {
		name       string
		db         Pinger
		wantCode   int
		wantStatus string
		wantDB     string
	}{
		{"tanpa database", nil, http.StatusOK, "ok", "disabled"},
		{"database sehat", fakePinger{}, http.StatusOK, "ok", "ok"},
		{"database mati", fakePinger{err: errors.New("koneksi ditolak")}, http.StatusServiceUnavailable, "degraded", "unreachable"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			router := NewRouter(config.Config{Env: "test"}, Deps{DB: tt.db})

			req := httptest.NewRequest(http.MethodGet, "/api/health", nil)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)

			if rec.Code != tt.wantCode {
				t.Fatalf("status HTTP = %d, ingin %d", rec.Code, tt.wantCode)
			}

			var body map[string]string
			if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
				t.Fatalf("respons bukan JSON: %v", err)
			}
			if body["status"] != tt.wantStatus {
				t.Errorf("status = %q, ingin %q", body["status"], tt.wantStatus)
			}
			if body["database"] != tt.wantDB {
				t.Errorf("database = %q, ingin %q", body["database"], tt.wantDB)
			}
		})
	}
}

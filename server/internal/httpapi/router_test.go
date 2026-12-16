package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"taktertinggal/server/internal/config"
)

func TestHealth(t *testing.T) {
	router := NewRouter(config.Config{Env: "test"})

	req := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, ingin %d", rec.Code, http.StatusOK)
	}

	var body map[string]string
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("respons bukan JSON: %v", err)
	}
	if body["status"] != "ok" {
		t.Errorf("status = %q, ingin \"ok\"", body["status"])
	}
}

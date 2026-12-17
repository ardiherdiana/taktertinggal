// Package httpapi berisi router dan handler REST API.
package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"taktertinggal/server/internal/config"
)

// Pinger dipenuhi oleh *pgxpool.Pool. Nil berarti server berjalan tanpa database.
type Pinger interface {
	Ping(ctx context.Context) error
}

func NewRouter(cfg config.Config, db Pinger) http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)
	r.Use(middleware.Timeout(30 * time.Second))

	r.Route("/api", func(r chi.Router) {
		r.Get("/health", health(cfg, db))
	})

	return r
}

// health melaporkan status server dan database. Bila database dipakai tetapi
// tidak bisa dihubungi, statusnya "degraded" dengan kode 503.
func health(cfg config.Config, db Pinger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body := map[string]string{
			"status":   "ok",
			"env":      cfg.Env,
			"database": "disabled",
		}
		code := http.StatusOK

		if db != nil {
			ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
			defer cancel()
			if err := db.Ping(ctx); err != nil {
				body["status"] = "degraded"
				body["database"] = "unreachable"
				code = http.StatusServiceUnavailable
			} else {
				body["database"] = "ok"
			}
		}

		writeJSON(w, code, body)
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

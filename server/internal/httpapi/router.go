// Package httpapi berisi router dan handler REST API.
package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"taktertinggal/server/internal/auth"
	"taktertinggal/server/internal/config"
)

// Pinger dipenuhi oleh *pgxpool.Pool. Nil berarti server berjalan tanpa database.
type Pinger interface {
	Ping(ctx context.Context) error
}

// Deps adalah dependensi handler. Field nil berarti fiturnya tidak aktif
// (misalnya server berjalan tanpa database).
type Deps struct {
	DB        Pinger
	Forecasts ForecastReader
	Alerts    AlertReader
	Auth      Authenticator
	Pickups   PickupService
}

func NewRouter(cfg config.Config, deps Deps) http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)
	r.Use(middleware.Timeout(30 * time.Second))

	r.Route("/api", func(r chi.Router) {
		r.Get("/health", health(cfg, deps.DB))
		r.Get("/regions/{id}/forecast", regionForecast(deps.Forecasts, time.Now))
		r.Get("/regions/{id}/alert", regionAlert(deps.Alerts, time.Now))

		// Akun. Prakiraan dan level di atas sengaja terbuka (data publik
		// BMKG, dipakai juga di halaman depan); data pribadi wajib masuk.
		r.Post("/auth/register", register(deps.Auth))
		r.Post("/auth/login", login(deps.Auth))
		r.Group(func(r chi.Router) {
			r.Use(requireAuth(deps.Auth))
			r.Post("/auth/logout", logout(deps.Auth))
			r.Get("/me", me)
			r.With(requireRole(auth.RoleAdmin, auth.RoleRTHead)).Post("/users", createUser(deps.Auth))

			// Jemput: daftar prioritas per RT dan status warga. Aturan akses
			// per peran dan level ada di paket pickup.
			if p := deps.Pickups; p != nil {
				r.With(requireRole(auth.RoleVolunteer, auth.RoleRTHead, auth.RoleAdmin)).
					Get("/regions/{id}/pickups", pickupList(p))
				r.Get("/residents/{id}/status", residentStatus(p))
				r.Post("/residents/{id}/status", reportStatus(p))
				r.Group(func(r chi.Router) {
					r.Use(requireRole(auth.RoleVolunteer, auth.RoleRTHead))
					r.Post("/residents/{id}/pickup/claim", pickupAction(p.Claim))
					r.Post("/residents/{id}/pickup/complete", pickupAction(p.Complete))
					r.Post("/residents/{id}/pickup/release", pickupAction(p.Release))
				})
			} else {
				r.Get("/regions/{id}/pickups", pickupDisabled)
				r.HandleFunc("/residents/*", pickupDisabled)
			}
		})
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

// errorBody adalah bentuk galat API: kode berbahasa Inggris untuk program,
// pesan berbahasa Indonesia untuk manusia.
type errorBody struct {
	Error   string `json:"error"`
	Message string `json:"message"`
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, errorBody{Error: code, Message: message})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

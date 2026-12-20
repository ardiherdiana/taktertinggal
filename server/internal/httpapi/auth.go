package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"taktertinggal/server/internal/auth"
	"taktertinggal/server/internal/password"
)

// Authenticator dipenuhi oleh *auth.Service.
type Authenticator interface {
	Register(ctx context.Context, in auth.RegisterInput) (auth.User, auth.Session, error)
	Login(ctx context.Context, phone, password string) (auth.User, auth.Session, error)
	Authenticate(ctx context.Context, token string) (auth.User, error)
	Logout(ctx context.Context, token string) error
	CreateUser(ctx context.Context, actor auth.User, in auth.RegisterInput) (auth.User, error)
}

// maxBodyBytes membatasi ukuran body JSON permintaan akun.
const maxBodyBytes = 8 << 10

type userJSON struct {
	ID          int64  `json:"id"`
	Phone       string `json:"phone"`
	FullName    string `json:"full_name"`
	Role        string `json:"role"`
	RTID        *int64 `json:"rt_id"`
	HouseholdID *int64 `json:"household_id"`
}

func toUserJSON(u auth.User) userJSON {
	return userJSON{ID: u.ID, Phone: u.Phone, FullName: u.FullName, Role: u.Role, RTID: u.RTID, HouseholdID: u.HouseholdID}
}

type sessionJSON struct {
	Token     string   `json:"token"`
	TokenType string   `json:"token_type"`
	ExpiresAt string   `json:"expires_at"`
	User      userJSON `json:"user"`
}

func toSessionJSON(u auth.User, s auth.Session) sessionJSON {
	return sessionJSON{Token: s.Token, TokenType: "Bearer", ExpiresAt: s.ExpiresAt.UTC().Format(time.RFC3339), User: toUserJSON(u)}
}

type registerRequest struct {
	Phone    string `json:"phone"`
	Password string `json:"password"`
	FullName string `json:"full_name"`
	Role     string `json:"role"`
	RTID     *int64 `json:"rt_id"`
}

func (r registerRequest) input() auth.RegisterInput {
	return auth.RegisterInput{Phone: r.Phone, Password: r.Password, FullName: r.FullName, Role: r.Role, RTID: r.RTID}
}

type loginRequest struct {
	Phone    string `json:"phone"`
	Password string `json:"password"`
}

// decodeJSON membaca body JSON yang ukurannya dibatasi dan menolak field
// yang tidak dikenal.
func decodeJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "body harus JSON yang valid dengan field yang dikenal")
		return false
	}
	return true
}

// writeAuthError memetakan galat paket auth ke respons API.
func writeAuthError(w http.ResponseWriter, r *http.Request, err error) {
	var tooMany *auth.TooManyAttemptsError
	switch {
	case errors.As(err, &tooMany):
		w.Header().Set("Retry-After", strconv.Itoa(tooMany.RetryAfterSeconds))
		writeError(w, http.StatusTooManyRequests, "too_many_attempts", err.Error())
	case errors.Is(err, auth.ErrInvalidPhone):
		writeError(w, http.StatusBadRequest, "invalid_phone", err.Error())
	case errors.Is(err, password.ErrLength):
		writeError(w, http.StatusBadRequest, "invalid_password", err.Error())
	case errors.Is(err, auth.ErrInvalidName):
		writeError(w, http.StatusBadRequest, "invalid_name", err.Error())
	case errors.Is(err, auth.ErrInvalidRole):
		writeError(w, http.StatusBadRequest, "invalid_role", err.Error())
	case errors.Is(err, auth.ErrInvalidRT):
		writeError(w, http.StatusBadRequest, "invalid_rt", err.Error())
	case errors.Is(err, auth.ErrPhoneTaken):
		writeError(w, http.StatusConflict, "phone_taken", err.Error())
	case errors.Is(err, auth.ErrInvalidCredentials):
		w.Header().Set("WWW-Authenticate", "Bearer")
		writeError(w, http.StatusUnauthorized, "invalid_credentials", err.Error())
	case errors.Is(err, auth.ErrInvalidToken):
		w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token"`)
		writeError(w, http.StatusUnauthorized, "invalid_token", err.Error())
	case errors.Is(err, auth.ErrAccountDisabled):
		writeError(w, http.StatusForbidden, "account_disabled", err.Error())
	case errors.Is(err, auth.ErrForbidden):
		writeError(w, http.StatusForbidden, "forbidden", err.Error())
	default:
		// Pesan galat bisa memuat data pribadi: catat jenisnya saja tanpa
		// nomor HP.
		slog.ErrorContext(r.Context(), "galat akun", "path", r.URL.Path, "err", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "terjadi galat di server")
	}
}

func authDisabled(w http.ResponseWriter) {
	writeError(w, http.StatusServiceUnavailable, "database_disabled", "server berjalan tanpa database")
}

// register melayani POST /api/auth/register: warga atau keluarga mendaftar
// sendiri, lalu langsung mendapat sesi.
func register(a Authenticator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if a == nil {
			authDisabled(w)
			return
		}
		var req registerRequest
		if !decodeJSON(w, r, &req) {
			return
		}
		u, s, err := a.Register(r.Context(), req.input())
		if err != nil {
			writeAuthError(w, r, err)
			return
		}
		writeJSON(w, http.StatusCreated, toSessionJSON(u, s))
	}
}

// login melayani POST /api/auth/login.
func login(a Authenticator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if a == nil {
			authDisabled(w)
			return
		}
		var req loginRequest
		if !decodeJSON(w, r, &req) {
			return
		}
		u, s, err := a.Login(r.Context(), req.Phone, req.Password)
		if err != nil {
			writeAuthError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, toSessionJSON(u, s))
	}
}

// logout melayani POST /api/auth/logout: menghapus sesi token yang dipakai.
func logout(a Authenticator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tok, _ := bearerToken(r)
		if err := a.Logout(r.Context(), tok); err != nil {
			writeAuthError(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// me melayani GET /api/me: akun yang sedang masuk.
func me(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFrom(r.Context())
	writeJSON(w, http.StatusOK, map[string]userJSON{"user": toUserJSON(u)})
}

// createUser melayani POST /api/users: admin membuat akun ketua RT,
// relawan, warga, atau keluarga; ketua RT membuat akun relawan di RT-nya.
func createUser(a Authenticator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		actor, _ := auth.UserFrom(r.Context())
		var req registerRequest
		if !decodeJSON(w, r, &req) {
			return
		}
		u, err := a.CreateUser(r.Context(), actor, req.input())
		if err != nil {
			writeAuthError(w, r, err)
			return
		}
		writeJSON(w, http.StatusCreated, map[string]userJSON{"user": toUserJSON(u)})
	}
}

// bearerToken membaca token dari header "Authorization: Bearer <token>".
func bearerToken(r *http.Request) (string, bool) {
	h := r.Header.Get("Authorization")
	scheme, tok, ok := strings.Cut(h, " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	tok = strings.TrimSpace(tok)
	return tok, tok != ""
}

// requireAuth menolak permintaan tanpa sesi yang valid dan menyimpan
// pengguna di context untuk handler berikutnya.
func requireAuth(a Authenticator) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if a == nil {
				authDisabled(w)
				return
			}
			tok, ok := bearerToken(r)
			if !ok {
				w.Header().Set("WWW-Authenticate", "Bearer")
				writeError(w, http.StatusUnauthorized, "unauthorized", "silakan masuk dulu")
				return
			}
			u, err := a.Authenticate(r.Context(), tok)
			if err != nil {
				writeAuthError(w, r, err)
				return
			}
			next.ServeHTTP(w, r.WithContext(auth.WithUser(r.Context(), u)))
		})
	}
}

// requireRole hanya meneruskan pengguna dengan salah satu peran yang
// disebut. Harus dipasang setelah requireAuth.
func requireRole(roles ...string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			u, ok := auth.UserFrom(r.Context())
			if !ok || !slices.Contains(roles, u.Role) {
				writeError(w, http.StatusForbidden, "forbidden", auth.ErrForbidden.Error())
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

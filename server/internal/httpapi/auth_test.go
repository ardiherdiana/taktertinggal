package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"taktertinggal/server/internal/auth"
	"taktertinggal/server/internal/config"
	"taktertinggal/server/internal/password"
)

const goodToken = "tokenbaik-0123456789abcdefghijklmnopqrstuv"

// fakeAuth mengenali beberapa token tetap dengan peran berbeda.
type fakeAuth struct {
	users      map[string]auth.User // token -> pengguna
	loginErr   error
	registerIn auth.RegisterInput
	createdBy  auth.User
	loggedOut  string
}

func newFakeAuth() *fakeAuth {
	rt := int64(3)
	return &fakeAuth{users: map[string]auth.User{
		goodToken:       {ID: 10, Phone: "+6280000000010", FullName: "Pak Budi (Demo)", Role: auth.RoleResident, RTID: &rt},
		"token-rt":      {ID: 2, Phone: "+6280000000002", FullName: "Ketua RT", Role: auth.RoleRTHead, RTID: &rt},
		"token-admin":   {ID: 1, Phone: "+6280000000001", FullName: "Admin", Role: auth.RoleAdmin},
		"token-mati":    {ID: 99, Role: auth.RoleResident},
		"token-relawan": {ID: 4, Role: auth.RoleVolunteer, RTID: &rt},
	}}
}

func (f *fakeAuth) Register(_ context.Context, in auth.RegisterInput) (auth.User, auth.Session, error) {
	f.registerIn = in
	if _, err := auth.NormalizePhone(in.Phone); err != nil {
		return auth.User{}, auth.Session{}, err
	}
	if len(in.Password) < password.MinLength {
		return auth.User{}, auth.Session{}, password.ErrLength
	}
	return auth.User{ID: 50, Phone: "+6281234567890", FullName: in.FullName, Role: auth.RoleResident, RTID: in.RTID},
		auth.Session{Token: "token-baru", ExpiresAt: time.Date(2026, 12, 28, 1, 0, 0, 0, time.UTC)}, nil
}

func (f *fakeAuth) Login(_ context.Context, phone, pw string) (auth.User, auth.Session, error) {
	if f.loginErr != nil {
		return auth.User{}, auth.Session{}, f.loginErr
	}
	if _, err := auth.NormalizePhone(phone); err != nil {
		return auth.User{}, auth.Session{}, err
	}
	if pw != "demo1234" {
		return auth.User{}, auth.Session{}, auth.ErrInvalidCredentials
	}
	return f.users[goodToken], auth.Session{Token: goodToken, ExpiresAt: time.Date(2026, 12, 28, 1, 0, 0, 0, time.UTC)}, nil
}

func (f *fakeAuth) Authenticate(_ context.Context, tok string) (auth.User, error) {
	if tok == "token-mati" {
		return auth.User{}, auth.ErrAccountDisabled
	}
	u, ok := f.users[tok]
	if !ok {
		return auth.User{}, auth.ErrInvalidToken
	}
	return u, nil
}

func (f *fakeAuth) Logout(_ context.Context, tok string) error {
	f.loggedOut = tok
	return nil
}

func (f *fakeAuth) CreateUser(_ context.Context, actor auth.User, in auth.RegisterInput) (auth.User, error) {
	f.createdBy = actor
	if actor.Role == auth.RoleRTHead && in.Role != auth.RoleVolunteer {
		return auth.User{}, auth.ErrForbidden
	}
	return auth.User{ID: 60, Phone: "+6280000000030", FullName: in.FullName, Role: in.Role, RTID: actor.RTID}, nil
}

func do(t *testing.T, h http.Handler, method, path, token, body string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var out map[string]any
	if rec.Body.Len() > 0 {
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("respons bukan JSON: %s", rec.Body)
		}
	}
	return rec, out
}

func TestAuthEndpoints(t *testing.T) {
	fake := newFakeAuth()
	h := NewRouter(config.Config{Env: "test"}, Deps{Auth: fake})

	tests := []struct {
		name, method, path, token, body string
		wantCode                        int
		wantErr                         string
	}{
		{"daftar berhasil", "POST", "/api/auth/register", "", `{"phone":"081234567890","password":"demo1234","full_name":"Warga","rt_id":3}`, 201, ""},
		{"daftar nomor HP salah format", "POST", "/api/auth/register", "", `{"phone":"12ab","password":"demo1234","full_name":"Warga","rt_id":3}`, 400, "invalid_phone"},
		{"daftar sandi pendek", "POST", "/api/auth/register", "", `{"phone":"081234567890","password":"pendek","full_name":"Warga","rt_id":3}`, 400, "invalid_password"},
		{"daftar field asing", "POST", "/api/auth/register", "", `{"phone":"081234567890","password":"demo1234","is_admin":true}`, 400, "invalid_body"},
		{"daftar body rusak", "POST", "/api/auth/register", "", `{"phone":`, 400, "invalid_body"},
		{"masuk berhasil", "POST", "/api/auth/login", "", `{"phone":"+6280000000010","password":"demo1234"}`, 200, ""},
		{"masuk sandi salah", "POST", "/api/auth/login", "", `{"phone":"+6280000000010","password":"salah1234"}`, 401, "invalid_credentials"},
		{"masuk nomor salah format", "POST", "/api/auth/login", "", `{"phone":"0812","password":"demo1234"}`, 400, "invalid_phone"},
		{"me tanpa token", "GET", "/api/me", "", "", 401, "unauthorized"},
		{"me token salah", "GET", "/api/me", "token-palsu", "", 401, "invalid_token"},
		{"me akun nonaktif", "GET", "/api/me", "token-mati", "", 403, "account_disabled"},
		{"me berhasil", "GET", "/api/me", goodToken, "", 200, ""},
		{"buat akun oleh warga ditolak", "POST", "/api/users", goodToken, `{"phone":"080000000030","password":"demo1234","full_name":"X","role":"volunteer"}`, 403, "forbidden"},
		{"buat akun oleh relawan ditolak", "POST", "/api/users", "token-relawan", `{"phone":"080000000030","password":"demo1234","full_name":"X","role":"volunteer"}`, 403, "forbidden"},
		{"buat akun tanpa token", "POST", "/api/users", "", `{}`, 401, "unauthorized"},
		{"ketua RT membuat ketua RT ditolak", "POST", "/api/users", "token-rt", `{"phone":"080000000030","password":"demo1234","full_name":"X","role":"rt_head"}`, 403, "forbidden"},
		{"ketua RT membuat relawan", "POST", "/api/users", "token-rt", `{"phone":"080000000030","password":"demo1234","full_name":"Relawan Baru","role":"volunteer"}`, 201, ""},
		{"admin membuat ketua RT", "POST", "/api/users", "token-admin", `{"phone":"080000000031","password":"demo1234","full_name":"Ketua Baru","role":"rt_head","rt_id":3}`, 201, ""},
		{"keluar", "POST", "/api/auth/logout", goodToken, "", 204, ""},
		{"keluar token salah", "POST", "/api/auth/logout", "token-palsu", "", 401, "invalid_token"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec, body := do(t, h, tt.method, tt.path, tt.token, tt.body)
			if rec.Code != tt.wantCode {
				t.Fatalf("status HTTP = %d, ingin %d (%s)", rec.Code, tt.wantCode, rec.Body)
			}
			if tt.wantErr != "" && (body["error"] != tt.wantErr || body["message"] == "") {
				t.Errorf("galat = %v, ingin %q", body, tt.wantErr)
			}
			if tt.wantCode == 401 && rec.Header().Get("WWW-Authenticate") == "" {
				t.Error("401 tanpa header WWW-Authenticate")
			}
		})
	}

	// Isi respons masuk: token, jenis, waktu kedaluwarsa, dan akun tanpa hash.
	_, body := do(t, h, "POST", "/api/auth/login", "", `{"phone":"+6280000000010","password":"demo1234"}`)
	user, _ := body["user"].(map[string]any)
	if body["token"] != goodToken || body["token_type"] != "Bearer" || body["expires_at"] != "2026-12-28T01:00:00Z" ||
		user["role"] != "resident" || user["phone"] != "+6280000000010" {
		t.Errorf("respons masuk = %v", body)
	}
	if _, ok := user["password_hash"]; ok {
		t.Error("respons memuat hash kata sandi")
	}
	if fake.loggedOut != goodToken {
		t.Errorf("token yang dikeluarkan = %q", fake.loggedOut)
	}
	if fake.createdBy.Role != auth.RoleAdmin {
		t.Errorf("CreateUser terakhir dipanggil oleh %+v", fake.createdBy)
	}
	if fake.registerIn.RTID == nil || *fake.registerIn.RTID != 3 {
		t.Errorf("rt_id daftar = %v", fake.registerIn.RTID)
	}
}

func TestLoginTooManyAttempts(t *testing.T) {
	fake := newFakeAuth()
	fake.loginErr = &auth.TooManyAttemptsError{RetryAfterSeconds: 120}
	h := NewRouter(config.Config{Env: "test"}, Deps{Auth: fake})
	rec, body := do(t, h, "POST", "/api/auth/login", "", `{"phone":"081234567890","password":"demo1234"}`)
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") != "120" || body["error"] != "too_many_attempts" {
		t.Errorf("status %d, Retry-After %q, body %v", rec.Code, rec.Header().Get("Retry-After"), body)
	}
}

func TestAuthWithoutDatabase(t *testing.T) {
	h := NewRouter(config.Config{Env: "test"}, Deps{})
	for _, c := range []struct{ method, path string }{
		{"POST", "/api/auth/register"}, {"POST", "/api/auth/login"}, {"GET", "/api/me"}, {"POST", "/api/users"},
	} {
		rec, body := do(t, h, c.method, c.path, goodToken, `{}`)
		if rec.Code != http.StatusServiceUnavailable || body["error"] != "database_disabled" {
			t.Errorf("%s %s: %d %v", c.method, c.path, rec.Code, body)
		}
	}
}

func TestBearerToken(t *testing.T) {
	for h, want := range map[string]string{
		"Bearer abc":   "abc",
		"bearer abc":   "abc",
		"Bearer  abc ": "abc",
		"Basic abc":    "",
		"Bearer":       "",
		"Bearer ":      "",
		"":             "",
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.Header.Set("Authorization", h)
		got, ok := bearerToken(r)
		if got != want || ok != (want != "") {
			t.Errorf("bearerToken(%q) = %q, %v", h, got, ok)
		}
	}
}

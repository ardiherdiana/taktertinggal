package auth

import (
	"context"
	"errors"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"taktertinggal/server/internal/db"
	"taktertinggal/server/internal/dbtest"
	"taktertinggal/server/internal/password"
)

const demoPassword = "demo1234"

// clock adalah waktu buatan yang bisa dimajukan.
type clock struct{ t time.Time }

func (c *clock) now() time.Time      { return c.t }
func (c *clock) add(d time.Duration) { c.t = c.t.Add(d) }

// setup membuat database bermigrasi dengan satu kelurahan, RW, dan dua RT.
func setup(t *testing.T) (*Service, *clock, int64, int64) {
	t.Helper()
	pool := dbtest.New(t)
	ctx := context.Background()
	if err := db.Migrate(ctx, pool, nil); err != nil {
		t.Fatal(err)
	}
	var kel, rw, rt1, rt2 int64
	err := pool.QueryRow(ctx, `INSERT INTO regions (kind, code, name, adm4) VALUES ('kelurahan', '31.75.03.1001', 'Kampung Melayu', '31.75.03.1001') RETURNING id`).Scan(&kel)
	if err == nil {
		err = pool.QueryRow(ctx, `INSERT INTO regions (kind, code, name, parent_id, parent_kind) VALUES ('rw', '31.75.03.1001.RW01', 'RW 01', $1, 'kelurahan') RETURNING id`, kel).Scan(&rw)
	}
	if err == nil {
		err = pool.QueryRow(ctx, `INSERT INTO regions (kind, code, name, parent_id, parent_kind) VALUES ('rt', '31.75.03.1001.RW01.RT001', 'RT 001', $1, 'rw') RETURNING id`, rw).Scan(&rt1)
	}
	if err == nil {
		err = pool.QueryRow(ctx, `INSERT INTO regions (kind, code, name, parent_id, parent_kind) VALUES ('rt', '31.75.03.1001.RW01.RT002', 'RT 002', $1, 'rw') RETURNING id`, rw).Scan(&rt2)
	}
	if err != nil {
		t.Fatal(err)
	}
	c := &clock{t: time.Date(2026, 12, 21, 1, 0, 0, 0, time.UTC)}
	s := NewService(pool)
	s.Now = c.now
	s.HashPassword = fastHash
	return s, c, rt1, rt2
}

// fastHash sama dengan password.Hash (termasuk batas panjang) tetapi memakai
// cost bcrypt terendah supaya tes cepat. Kode produksi tetap cost 12.
func fastHash(plain string) (string, error) {
	if len(plain) < password.MinLength || len(plain) > password.MaxLength {
		return "", password.ErrLength
	}
	h, err := bcrypt.GenerateFromPassword([]byte(plain), bcrypt.MinCost)
	return string(h), err
}

func TestRegisterLoginLogout(t *testing.T) {
	t.Parallel()
	s, _, rt1, _ := setup(t)
	ctx := context.Background()

	u, sess, err := s.Register(ctx, RegisterInput{Phone: "0812-3456-7890", Password: demoPassword, FullName: "  Warga Uji ", RTID: &rt1})
	if err != nil {
		t.Fatal(err)
	}
	if u.Phone != "+6281234567890" || u.Role != RoleResident || u.FullName != "Warga Uji" || u.RTID == nil || *u.RTID != rt1 {
		t.Errorf("akun = %+v", u)
	}
	if len(sess.Token) != tokenLength {
		t.Errorf("token = %q", sess.Token)
	}
	got, err := s.Authenticate(ctx, sess.Token)
	if err != nil || got.ID != u.ID {
		t.Fatalf("Authenticate token daftar: %+v, %v", got, err)
	}

	// Token disimpan sebagai hash, bukan aslinya.
	var stored []byte
	if err := s.store.pool.QueryRow(ctx, `SELECT token_hash FROM sessions WHERE user_id = $1`, u.ID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if string(stored) == sess.Token || string(stored) != string(hashToken(sess.Token)) {
		t.Error("token_hash bukan hash SHA-256 token")
	}

	// Masuk dengan format nomor lain.
	u2, sess2, err := s.Login(ctx, "+62 812 3456 7890", demoPassword)
	if err != nil || u2.ID != u.ID || sess2.Token == sess.Token {
		t.Fatalf("Login: %+v, %v", u2, err)
	}

	// Keluar menghapus sesi itu saja.
	if err := s.Logout(ctx, sess2.Token); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Authenticate(ctx, sess2.Token); !errors.Is(err, ErrInvalidToken) {
		t.Errorf("token setelah keluar: %v, ingin ErrInvalidToken", err)
	}
	if _, err := s.Authenticate(ctx, sess.Token); err != nil {
		t.Errorf("sesi lain ikut terhapus: %v", err)
	}
	if err := s.Logout(ctx, "bukan-token"); err != nil {
		t.Errorf("Logout token asal-asalan: %v", err)
	}
}

func TestRegisterErrors(t *testing.T) {
	t.Parallel()
	s, _, rt1, _ := setup(t)
	ctx := context.Background()
	if _, _, err := s.Register(ctx, RegisterInput{Phone: "081234567890", Password: demoPassword, FullName: "Pertama", RTID: &rt1}); err != nil {
		t.Fatal(err)
	}
	bogus := int64(9999)
	tests := []struct {
		name string
		in   RegisterInput
		want error
	}{
		{"nomor HP salah format", RegisterInput{Phone: "12345", Password: demoPassword, FullName: "A", RTID: &rt1}, ErrInvalidPhone},
		{"nomor telepon rumah", RegisterInput{Phone: "0218190000", Password: demoPassword, FullName: "A", RTID: &rt1}, ErrInvalidPhone},
		{"nomor sudah terdaftar", RegisterInput{Phone: "+62 812-3456-7890", Password: demoPassword, FullName: "B", RTID: &rt1}, ErrPhoneTaken},
		{"kata sandi pendek", RegisterInput{Phone: "081200000001", Password: "1234567", FullName: "C", RTID: &rt1}, password.ErrLength},
		{"nama kosong", RegisterInput{Phone: "081200000002", Password: demoPassword, FullName: "   ", RTID: &rt1}, ErrInvalidName},
		{"warga tanpa RT", RegisterInput{Phone: "081200000003", Password: demoPassword, FullName: "D"}, ErrInvalidRT},
		{"RT tidak ada", RegisterInput{Phone: "081200000004", Password: demoPassword, FullName: "E", RTID: &bogus}, ErrInvalidRT},
		{"daftar sendiri sebagai relawan", RegisterInput{Phone: "081200000005", Password: demoPassword, FullName: "F", Role: RoleVolunteer, RTID: &rt1}, ErrInvalidRole},
		{"daftar sendiri sebagai admin", RegisterInput{Phone: "081200000006", Password: demoPassword, FullName: "G", Role: RoleAdmin}, ErrInvalidRole},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, _, err := s.Register(ctx, tt.in); !errors.Is(err, tt.want) {
				t.Errorf("galat = %v, ingin %v", err, tt.want)
			}
		})
	}
	// Keluarga boleh tanpa RT.
	if u, _, err := s.Register(ctx, RegisterInput{Phone: "081200000007", Password: demoPassword, FullName: "Anak", Role: RoleFamily}); err != nil || u.RTID != nil {
		t.Errorf("keluarga tanpa RT: %+v, %v", u, err)
	}
}

func TestLoginFailures(t *testing.T) {
	t.Parallel()
	s, c, rt1, _ := setup(t)
	s.MaxFailures = 3
	ctx := context.Background()
	u, _, err := s.Register(ctx, RegisterInput{Phone: "081234567890", Password: demoPassword, FullName: "Warga", RTID: &rt1})
	if err != nil {
		t.Fatal(err)
	}

	if _, _, err := s.Login(ctx, "0812", demoPassword); !errors.Is(err, ErrInvalidPhone) {
		t.Errorf("nomor salah format: %v", err)
	}
	if _, _, err := s.Login(ctx, "081299999999", demoPassword); !errors.Is(err, ErrInvalidCredentials) {
		t.Errorf("nomor tidak terdaftar: %v", err)
	}
	// Dua kali sandi salah, lalu yang ketiga mencapai batas.
	for i := 0; i < 3; i++ {
		if _, _, err := s.Login(ctx, "081234567890", "salah12345"); !errors.Is(err, ErrInvalidCredentials) {
			t.Fatalf("sandi salah ke-%d: %v", i+1, err)
		}
	}
	var tooMany *TooManyAttemptsError
	if _, _, err := s.Login(ctx, "081234567890", demoPassword); !errors.As(err, &tooMany) || tooMany.RetryAfterSeconds != 900 {
		t.Fatalf("setelah 3 gagal: %v, ingin TooManyAttemptsError 900 detik", err)
	}
	// Setelah jendela lewat, sandi benar diterima lagi.
	c.add(DefaultFailureWindow)
	if _, _, err := s.Login(ctx, "081234567890", demoPassword); err != nil {
		t.Fatalf("setelah jendela lewat: %v", err)
	}

	// Akun nonaktif: sandi benar tetap ditolak, sesi lama juga.
	_, sess, err := s.Login(ctx, "081234567890", demoPassword)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.store.pool.Exec(ctx, `UPDATE users SET is_active = false WHERE id = $1`, u.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Login(ctx, "081234567890", demoPassword); !errors.Is(err, ErrAccountDisabled) {
		t.Errorf("login akun nonaktif: %v", err)
	}
	if _, err := s.Authenticate(ctx, sess.Token); !errors.Is(err, ErrAccountDisabled) {
		t.Errorf("token akun nonaktif: %v", err)
	}
}

func TestSessionExpiry(t *testing.T) {
	t.Parallel()
	s, c, rt1, _ := setup(t)
	ctx := context.Background()
	_, sess, err := s.Register(ctx, RegisterInput{Phone: "081234567890", Password: demoPassword, FullName: "Warga", RTID: &rt1})
	if err != nil {
		t.Fatal(err)
	}
	if want := c.t.Add(DefaultIdleTTL); !sess.ExpiresAt.Equal(want) {
		t.Errorf("expires_at = %v, ingin %v", sess.ExpiresAt, want)
	}

	// Tidak dipakai lebih dari 7 hari: kedaluwarsa.
	c.add(DefaultIdleTTL)
	if _, err := s.Authenticate(ctx, sess.Token); !errors.Is(err, ErrInvalidToken) {
		t.Errorf("token menganggur 7 hari: %v, ingin ErrInvalidToken", err)
	}

	// Dipakai tiap 6 hari: tetap hidup, tetapi tidak lebih dari 30 hari.
	_, sess, err = s.Login(ctx, "081234567890", demoPassword)
	if err != nil {
		t.Fatal(err)
	}
	start := c.t
	for c.t.Sub(start) < DefaultMaxAge-6*24*time.Hour {
		c.add(6 * 24 * time.Hour)
		if _, err := s.Authenticate(ctx, sess.Token); err != nil {
			t.Fatalf("hari ke-%v: %v", c.t.Sub(start).Hours()/24, err)
		}
	}
	c.t = start.Add(DefaultMaxAge)
	if _, err := s.Authenticate(ctx, sess.Token); !errors.Is(err, ErrInvalidToken) {
		t.Errorf("token 30 hari: %v, ingin ErrInvalidToken", err)
	}

	// Token yang bentuknya salah atau tidak dikenal.
	other, _ := newToken()
	for _, tok := range []string{"", "abc", other} {
		if _, err := s.Authenticate(ctx, tok); !errors.Is(err, ErrInvalidToken) {
			t.Errorf("token %q: %v", tok, err)
		}
	}
}

func TestCreateUser(t *testing.T) {
	t.Parallel()
	s, _, rt1, rt2 := setup(t)
	ctx := context.Background()
	admin, err := s.store.insertUser(ctx, newUser{Phone: "+6280000000001", Hash: mustHash(t), FullName: "Admin", Role: RoleAdmin})
	if err != nil {
		t.Fatal(err)
	}
	head, err := s.CreateUser(ctx, admin, RegisterInput{Phone: "080000000002", Password: demoPassword, FullName: "Ketua RT", Role: RoleRTHead, RTID: &rt1})
	if err != nil || head.Role != RoleRTHead {
		t.Fatalf("admin membuat ketua RT: %+v, %v", head, err)
	}

	// Ketua RT membuat relawan: RT otomatis RT-nya sendiri.
	vol, err := s.CreateUser(ctx, head, RegisterInput{Phone: "080000000004", Password: demoPassword, FullName: "Relawan", Role: RoleVolunteer})
	if err != nil || vol.RTID == nil || *vol.RTID != rt1 {
		t.Fatalf("ketua RT membuat relawan: %+v, %v", vol, err)
	}

	tests := []struct {
		name  string
		actor User
		in    RegisterInput
		want  error
	}{
		{"ketua RT membuat relawan di RT lain", head, RegisterInput{Phone: "080000000005", Password: demoPassword, FullName: "X", Role: RoleVolunteer, RTID: &rt2}, ErrForbidden},
		{"ketua RT membuat ketua RT", head, RegisterInput{Phone: "080000000006", Password: demoPassword, FullName: "X", Role: RoleRTHead, RTID: &rt1}, ErrForbidden},
		{"relawan membuat akun", vol, RegisterInput{Phone: "080000000007", Password: demoPassword, FullName: "X", Role: RoleVolunteer, RTID: &rt1}, ErrForbidden},
		{"admin membuat admin", admin, RegisterInput{Phone: "080000000008", Password: demoPassword, FullName: "X", Role: RoleAdmin}, ErrInvalidRole},
		{"admin membuat peran asing", admin, RegisterInput{Phone: "080000000009", Password: demoPassword, FullName: "X", Role: "superuser"}, ErrInvalidRole},
		{"admin membuat relawan tanpa RT", admin, RegisterInput{Phone: "080000000010", Password: demoPassword, FullName: "X", Role: RoleVolunteer}, ErrInvalidRT},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := s.CreateUser(ctx, tt.actor, tt.in); !errors.Is(err, tt.want) {
				t.Errorf("galat = %v, ingin %v", err, tt.want)
			}
		})
	}
}

func mustHash(t *testing.T) string {
	t.Helper()
	h, err := fastHash(demoPassword)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

package auth

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"taktertinggal/server/internal/password"
)

// Bawaan masa berlaku sesi. Sesi diperpanjang setiap kali dipakai (paling
// sering tiap TouchEvery) sampai IdleTTL sejak pemakaian terakhir, tetapi
// tidak pernah lebih dari MaxAge sejak masuk. Aplikasi tetap bisa dibuka
// tanpa sinyal karena data terakhir disimpan di HP; token hanya dibutuhkan
// saat menghubungi server.
const (
	DefaultIdleTTL       = 7 * 24 * time.Hour
	DefaultMaxAge        = 30 * 24 * time.Hour
	DefaultTouchEvery    = 10 * time.Minute
	DefaultMaxFailures   = 10
	DefaultFailureWindow = 15 * time.Minute
)

// Session adalah token yang diberikan ke client setelah daftar atau masuk.
type Session struct {
	Token     string
	ExpiresAt time.Time
}

// RegisterInput adalah data akun baru.
type RegisterInput struct {
	Phone    string
	Password string
	FullName string
	Role     string
	RTID     *int64
}

// Service menjalankan daftar, masuk, keluar, dan pemeriksaan token.
type Service struct {
	store *store

	// Field berikut boleh diubah sebelum Service dipakai (misalnya di tes).
	Now           func() time.Time
	IdleTTL       time.Duration
	MaxAge        time.Duration
	TouchEvery    time.Duration
	MaxFailures   int
	FailureWindow time.Duration
	// HashPassword meng-hash kata sandi baru. Bawaannya password.Hash
	// (bcrypt cost 12); tes boleh menggantinya dengan cost rendah.
	HashPassword func(string) (string, error)

	limiterOnce sync.Once
	limiter     *limiter
}

func NewService(pool *pgxpool.Pool) *Service {
	return &Service{
		store:         &store{pool: pool},
		Now:           time.Now,
		IdleTTL:       DefaultIdleTTL,
		MaxAge:        DefaultMaxAge,
		TouchEvery:    DefaultTouchEvery,
		MaxFailures:   DefaultMaxFailures,
		FailureWindow: DefaultFailureWindow,
		HashPassword:  password.Hash,
	}
}

func (s *Service) now() time.Time { return s.Now().UTC().Truncate(time.Microsecond) }

func (s *Service) lim() *limiter {
	s.limiterOnce.Do(func() { s.limiter = newLimiter(s.MaxFailures, s.FailureWindow) })
	return s.limiter
}

// Register membuat akun warga atau keluarga sendiri, lalu langsung masuk.
// Akun relawan, ketua RT, dan admin dibuat lewat CreateUser.
func (s *Service) Register(ctx context.Context, in RegisterInput) (User, Session, error) {
	if in.Role == "" {
		in.Role = RoleResident
	}
	if in.Role != RoleResident && in.Role != RoleFamily {
		return User{}, Session{}, ErrInvalidRole
	}
	u, err := s.create(ctx, in)
	if err != nil {
		return User{}, Session{}, err
	}
	sess, err := s.startSession(ctx, u.ID)
	return u, sess, err
}

// CreateUser membuat akun atas nama actor. Admin boleh membuat akun ketua
// RT, relawan, warga, dan keluarga. Ketua RT hanya boleh membuat akun
// relawan di RT-nya sendiri. Peran lain ditolak dengan ErrForbidden.
func (s *Service) CreateUser(ctx context.Context, actor User, in RegisterInput) (User, error) {
	switch actor.Role {
	case RoleAdmin:
		if in.Role == RoleAdmin || !ValidRole(in.Role) {
			return User{}, ErrInvalidRole
		}
	case RoleRTHead:
		if in.Role != RoleVolunteer {
			return User{}, ErrForbidden
		}
		if actor.RTID == nil || (in.RTID != nil && *in.RTID != *actor.RTID) {
			return User{}, ErrForbidden
		}
		in.RTID = actor.RTID
	default:
		return User{}, ErrForbidden
	}
	return s.create(ctx, in)
}

func (s *Service) create(ctx context.Context, in RegisterInput) (User, error) {
	phone, err := NormalizePhone(in.Phone)
	if err != nil {
		return User{}, err
	}
	name := strings.TrimSpace(in.FullName)
	if name == "" || utf8.RuneCountInString(name) > 100 {
		return User{}, ErrInvalidName
	}
	// Warga, relawan, dan ketua RT terikat pada satu RT (dijaga juga oleh
	// constraint users_role_needs_rt).
	if in.RTID == nil && in.Role != RoleFamily && in.Role != RoleAdmin {
		return User{}, ErrInvalidRT
	}
	hash, err := s.HashPassword(in.Password)
	if err != nil {
		return User{}, err
	}
	return s.store.insertUser(ctx, newUser{Phone: phone, Hash: hash, FullName: name, Role: in.Role, RTID: in.RTID})
}

// dummyHash dipakai saat nomor HP tidak terdaftar, supaya waktu respons
// tidak membocorkan nomor mana yang punya akun.
var dummyHash = sync.OnceValue(func() string {
	h, _ := password.Hash("bukan-kata-sandi-siapa-pun")
	return h
})

// Login memeriksa nomor HP dan kata sandi lalu membuat sesi baru. Nomor
// yang tidak terdaftar dan kata sandi yang salah sama-sama menghasilkan
// ErrInvalidCredentials.
func (s *Service) Login(ctx context.Context, phoneInput, plain string) (User, Session, error) {
	phone, err := NormalizePhone(phoneInput)
	if err != nil {
		return User{}, Session{}, err
	}
	now := s.now()
	if wait, blocked := s.lim().blocked(phone, now); blocked {
		return User{}, Session{}, &TooManyAttemptsError{RetryAfterSeconds: max(1, int(wait.Seconds()+0.5))}
	}

	u, hash, err := s.store.userByPhone(ctx, phone)
	if errors.Is(err, pgx.ErrNoRows) {
		password.Check(dummyHash(), plain)
		s.lim().fail(phone, now)
		return User{}, Session{}, ErrInvalidCredentials
	}
	if err != nil {
		return User{}, Session{}, err
	}
	if !password.Check(hash, plain) {
		s.lim().fail(phone, now)
		return User{}, Session{}, ErrInvalidCredentials
	}
	if !u.IsActive {
		return User{}, Session{}, ErrAccountDisabled
	}
	s.lim().reset(phone)

	if err := s.store.recordLogin(ctx, u.ID, now); err != nil {
		return User{}, Session{}, err
	}
	sess, err := s.startSession(ctx, u.ID)
	return u, sess, err
}

func (s *Service) startSession(ctx context.Context, userID int64) (Session, error) {
	now := s.now()
	tok, hash := newToken()
	exp := now.Add(min(s.IdleTTL, s.MaxAge))
	if err := s.store.createSession(ctx, userID, hash, now, exp); err != nil {
		return Session{}, err
	}
	return Session{Token: tok, ExpiresAt: exp}, nil
}

// Authenticate mengembalikan pemilik token. Token yang bentuknya salah, tidak
// dikenal, atau kedaluwarsa menghasilkan ErrInvalidToken.
func (s *Service) Authenticate(ctx context.Context, token string) (User, error) {
	hash, ok := parseToken(token)
	if !ok {
		return User{}, ErrInvalidToken
	}
	now := s.now()
	u, sr, err := s.store.sessionUser(ctx, hash, now)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrInvalidToken
	}
	if err != nil {
		return User{}, err
	}
	if !u.IsActive {
		return User{}, ErrAccountDisabled
	}
	if now.Sub(sr.LastUsedAt) >= s.TouchEvery {
		exp := now.Add(s.IdleTTL)
		if limit := sr.CreatedAt.Add(s.MaxAge); exp.After(limit) {
			exp = limit
		}
		if err := s.store.touchSession(ctx, sr.ID, now, exp); err != nil {
			return User{}, err
		}
	}
	return u, nil
}

// Logout menghapus sesi milik token. Token yang tidak dikenal diabaikan.
func (s *Service) Logout(ctx context.Context, token string) error {
	hash, ok := parseToken(token)
	if !ok {
		return nil
	}
	return s.store.deleteSession(ctx, hash)
}

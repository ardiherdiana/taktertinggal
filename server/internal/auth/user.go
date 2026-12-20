// Package auth mengurus akun: daftar dan masuk dengan nomor HP dan kata
// sandi, sesi berbasis token, dan aturan hak akses per peran.
//
// Semua pengguna wajib masuk, termasuk keluarga. Kata sandi di-hash dengan
// bcrypt (paket password). Token sesi acak 256 bit dikirim client lewat
// header "Authorization: Bearer <token>"; database hanya menyimpan hash
// SHA-256-nya.
package auth

import (
	"context"
	"errors"
)

// Peran pengguna, sama dengan CHECK pada kolom users.role.
const (
	RoleResident  = "resident"  // warga, termasuk warga rentan
	RoleFamily    = "family"    // keluarga yang memantau warga dari jauh
	RoleVolunteer = "volunteer" // relawan jemput di satu RT
	RoleRTHead    = "rt_head"   // ketua RT
	RoleAdmin     = "admin"     // admin kelurahan
)

// ValidRole bernilai true untuk peran yang dikenal.
func ValidRole(r string) bool {
	switch r {
	case RoleResident, RoleFamily, RoleVolunteer, RoleRTHead, RoleAdmin:
		return true
	}
	return false
}

// User adalah akun tanpa hash kata sandi.
type User struct {
	ID          int64
	Phone       string
	FullName    string
	Role        string
	RTID        *int64
	HouseholdID *int64
	IsActive    bool
}

// Galat yang dipetakan handler ke kode galat API.
var (
	ErrInvalidPhone       = errors.New("nomor HP harus nomor seluler Indonesia, misalnya 0812xxxxxxxx atau +62812xxxxxxxx")
	ErrInvalidName        = errors.New("nama wajib diisi, paling banyak 100 karakter")
	ErrInvalidRole        = errors.New("peran tidak boleh dipilih untuk akun ini")
	ErrInvalidRT          = errors.New("RT tidak ditemukan atau wajib diisi untuk peran ini")
	ErrPhoneTaken         = errors.New("nomor HP sudah terdaftar")
	ErrInvalidCredentials = errors.New("nomor HP atau kata sandi salah")
	ErrAccountDisabled    = errors.New("akun dinonaktifkan, hubungi ketua RT atau admin kelurahan")
	ErrInvalidToken       = errors.New("sesi tidak valid atau sudah kedaluwarsa, silakan masuk lagi")
	ErrForbidden          = errors.New("peran Anda tidak boleh melakukan ini")
)

// TooManyAttemptsError berarti terlalu banyak percobaan masuk yang gagal
// untuk satu nomor HP.
type TooManyAttemptsError struct {
	RetryAfterSeconds int
}

func (e *TooManyAttemptsError) Error() string {
	return "terlalu banyak percobaan masuk yang gagal, coba lagi nanti"
}

type ctxKey struct{}

// WithUser menyimpan pengguna yang sudah masuk di context.
func WithUser(ctx context.Context, u User) context.Context {
	return context.WithValue(ctx, ctxKey{}, u)
}

// UserFrom mengambil pengguna yang sudah masuk dari context.
func UserFrom(ctx context.Context) (User, bool) {
	u, ok := ctx.Value(ctxKey{}).(User)
	return u, ok
}

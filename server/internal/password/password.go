// Package password meng-hash dan memeriksa kata sandi pengguna dengan bcrypt.
package password

import (
	"fmt"

	"golang.org/x/crypto/bcrypt"
)

// Cost bcrypt. Sekitar 250 ms per hash di laptop biasa: cukup lambat untuk
// menghambat tebakan, cukup cepat untuk proses masuk.
const Cost = 12

const (
	MinLength = 8
	// bcrypt hanya memakai 72 byte pertama, jadi kata sandi lebih panjang ditolak.
	MaxLength = 72
)

var ErrLength = fmt.Errorf("kata sandi harus %d sampai %d karakter", MinLength, MaxLength)

// Hash mengembalikan hash bcrypt dari kata sandi.
func Hash(plain string) (string, error) {
	if len(plain) < MinLength || len(plain) > MaxLength {
		return "", ErrLength
	}
	h, err := bcrypt.GenerateFromPassword([]byte(plain), Cost)
	if err != nil {
		return "", err
	}
	return string(h), nil
}

// Check bernilai true bila kata sandi cocok dengan hash.
func Check(hash, plain string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(plain)) == nil
}

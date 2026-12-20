package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
)

// tokenBytes adalah panjang token acak (256 bit). Dalam base64url tanpa
// padding panjangnya 43 karakter.
const (
	tokenBytes  = 32
	tokenLength = 43
)

// newToken membuat token sesi acak beserta hash yang disimpan di database.
func newToken() (string, []byte) {
	b := make([]byte, tokenBytes)
	_, _ = rand.Read(b) // crypto/rand.Read tidak pernah gagal (Go 1.24+)
	tok := base64.RawURLEncoding.EncodeToString(b)
	return tok, hashToken(tok)
}

// parseToken memeriksa bentuk token sebelum menyentuh database dan
// mengembalikan hash-nya.
func parseToken(tok string) ([]byte, bool) {
	if len(tok) != tokenLength {
		return nil, false
	}
	if _, err := base64.RawURLEncoding.DecodeString(tok); err != nil {
		return nil, false
	}
	return hashToken(tok), true
}

func hashToken(tok string) []byte {
	h := sha256.Sum256([]byte(tok))
	return h[:]
}

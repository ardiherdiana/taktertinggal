package password

import (
	"strings"
	"testing"
)

func TestHashAndCheck(t *testing.T) {
	h, err := Hash("rahasia-123")
	if err != nil {
		t.Fatalf("Hash: %v", err)
	}
	if !strings.HasPrefix(h, "$2a$12$") {
		t.Errorf("hash = %q, ingin awalan $2a$12$", h)
	}
	if !Check(h, "rahasia-123") {
		t.Error("kata sandi benar ditolak")
	}
	if Check(h, "rahasia-124") {
		t.Error("kata sandi salah diterima")
	}
}

func TestHashLength(t *testing.T) {
	for _, pw := range []string{"", "pendek", strings.Repeat("a", MaxLength+1)} {
		if _, err := Hash(pw); err != ErrLength {
			t.Errorf("Hash(%d karakter) err = %v, ingin ErrLength", len(pw), err)
		}
	}
}

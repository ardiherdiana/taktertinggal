package auth

import (
	"errors"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
)

func TestNormalizePhone(t *testing.T) {
	ok := []struct{ in, want string }{
		{"081234567890", "+6281234567890"},
		{"+6281234567890", "+6281234567890"},
		{"6281234567890", "+6281234567890"},
		{"81234567890", "+6281234567890"},
		{"0812-3456-7890", "+6281234567890"},
		{" +62 812 3456 7890 ", "+6281234567890"},
		{"(0812) 3456.7890", "+6281234567890"},
		{"0812345678", "+62812345678"},       // 10 digit, terpendek
		{"0812345678901", "+62812345678901"}, // 13 digit, terpanjang
		{"+6280000000001", "+6280000000001"}, // akun demo
	}
	for _, tt := range ok {
		got, err := NormalizePhone(tt.in)
		if err != nil || got != tt.want {
			t.Errorf("NormalizePhone(%q) = %q, %v; ingin %q", tt.in, got, err, tt.want)
		}
	}
	bad := []string{
		"",
		"08123",           // terlalu pendek
		"08123456789012",  // terlalu panjang
		"0212345678",      // nomor telepon rumah (bukan 8)
		"+6581234567",     // nomor luar negeri
		"0812345678a",     // huruf
		"0812+345678",     // plus di tengah
		"++6281234567890", // plus ganda
		"0812_3456_7890",  // pemisah tidak dikenal
		"٠٨١٢٣٤٥٦٧٨٩٠",    // angka Arab-Indik
	}
	for _, in := range bad {
		if got, err := NormalizePhone(in); !errors.Is(err, ErrInvalidPhone) {
			t.Errorf("NormalizePhone(%q) = %q, %v; ingin ErrInvalidPhone", in, got, err)
		}
	}
}

func TestToken(t *testing.T) {
	tok, hash := newToken()
	if len(tok) != tokenLength || len(hash) != 32 {
		t.Fatalf("token %d karakter, hash %d byte", len(tok), len(hash))
	}
	got, ok := parseToken(tok)
	if !ok || string(got) != string(hash) {
		t.Error("parseToken tidak cocok dengan newToken")
	}
	other, _ := newToken()
	if other == tok {
		t.Error("dua token sama")
	}
	for _, bad := range []string{"", "abc", tok + "x", tok[:42] + "!", tok[:42] + "="} {
		if _, ok := parseToken(bad); ok {
			t.Errorf("parseToken(%q) harus ditolak", bad)
		}
	}
}

func TestLimiter(t *testing.T) {
	l := newLimiter(3, 15*time.Minute)
	now := time.Date(2026, 12, 21, 1, 0, 0, 0, time.UTC)
	for i := 0; i < 3; i++ {
		if _, b := l.blocked("a", now); b {
			t.Fatalf("terblokir setelah %d gagal", i)
		}
		l.fail("a", now.Add(time.Duration(i)*time.Minute))
	}
	wait, b := l.blocked("a", now.Add(5*time.Minute))
	if !b || wait != 10*time.Minute {
		t.Errorf("blocked = %v, %v; ingin true, 10m", b, wait)
	}
	if _, b := l.blocked("b", now); b {
		t.Error("nomor lain ikut terblokir")
	}
	if _, b := l.blocked("a", now.Add(15*time.Minute)); b {
		t.Error("masih terblokir setelah jendela lewat")
	}
	l.fail("c", now)
	l.reset("c")
	if _, ok := l.hits["c"]; ok {
		t.Error("reset tidak menghapus catatan")
	}
}

func TestDefaultHashIsBcrypt12(t *testing.T) {
	h, err := NewService(nil).HashPassword("demo1234")
	if err != nil {
		t.Fatal(err)
	}
	if cost, err := bcrypt.Cost([]byte(h)); err != nil || cost != 12 {
		t.Errorf("cost bcrypt = %d, %v; ingin 12", cost, err)
	}
}

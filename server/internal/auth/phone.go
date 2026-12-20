package auth

import (
	"regexp"
	"strings"
)

// Nomor seluler Indonesia tanpa awalan negara dan tanpa 0 di depan: diawali
// 8, total 9 sampai 12 digit (0812-3456-789 sampai 0812-3456-789012).
var nationalMobile = regexp.MustCompile(`^8[0-9]{8,11}$`)

// NormalizePhone mengubah nomor HP ke format E.164 (+62...) yang disimpan di
// database. Menerima 0812..., 62812..., +62812..., atau 812..., dengan spasi,
// tanda hubung, titik, atau kurung sebagai pemisah.
func NormalizePhone(s string) (string, error) {
	var b strings.Builder
	for i, r := range strings.TrimSpace(s) {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '+' && i == 0:
			b.WriteRune(r)
		case r == ' ' || r == '-' || r == '.' || r == '(' || r == ')':
		default:
			return "", ErrInvalidPhone
		}
	}
	d := b.String()
	switch {
	case strings.HasPrefix(d, "+62"):
		d = d[3:]
	case strings.HasPrefix(d, "+"):
		// Nomor luar negeri tidak didukung.
		return "", ErrInvalidPhone
	case strings.HasPrefix(d, "62"):
		d = d[2:]
	case strings.HasPrefix(d, "0"):
		d = d[1:]
	}
	if !nationalMobile.MatchString(d) {
		return "", ErrInvalidPhone
	}
	return "+62" + d, nil
}

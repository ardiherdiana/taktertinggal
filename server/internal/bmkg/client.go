package bmkg

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

const (
	// DefaultBaseURL adalah endpoint publik prakiraan BMKG per adm4.
	DefaultBaseURL = "https://api.bmkg.go.id/publik/prakiraan-cuaca"
	// DefaultUserAgent sengaja generik, tanpa nama atau kontak pribadi.
	DefaultUserAgent = "TakTertinggal/1.0"
	// DefaultTimeout membatasi satu permintaan, termasuk redirect.
	DefaultTimeout = 20 * time.Second

	// Respons satu kelurahan sekitar 10 KB. Batas ini menolak respons aneh
	// yang terlalu besar.
	maxBodyBytes = 2 << 20
)

// StatusError berarti BMKG membalas dengan kode HTTP selain 200.
type StatusError struct {
	Code int
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("BMKG membalas HTTP %d", e.Code)
}

// Client memanggil API prakiraan BMKG. Nilai nol tidak siap dipakai: buat
// dengan NewClient.
type Client struct {
	baseURL   string
	userAgent string
	http      *http.Client
}

// NewClient membuat klien. baseURL kosong berarti DefaultBaseURL, timeout
// nol berarti DefaultTimeout.
func NewClient(baseURL string, timeout time.Duration) *Client {
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	// http.Client mengikuti redirect (sampai 10 kali) dan meneruskan header
	// User-Agent ke alamat tujuan.
	return &Client{
		baseURL:   baseURL,
		userAgent: DefaultUserAgent,
		http:      &http.Client{Timeout: timeout},
	}
}

// Fetch mengambil prakiraan satu kelurahan. Selain hasil bacaan, Fetch juga
// mengembalikan body mentah untuk disimpan sebagai arsip.
func (c *Client) Fetch(ctx context.Context, adm4 string) (Forecast, []byte, error) {
	if !ValidAdm4(adm4) {
		return Forecast{}, nil, fmt.Errorf("kode adm4 tidak valid: %q", adm4)
	}

	u, err := url.Parse(c.baseURL)
	if err != nil {
		return Forecast{}, nil, fmt.Errorf("BMKG_BASE_URL tidak valid: %w", err)
	}
	q := u.Query()
	q.Set("adm4", adm4)
	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return Forecast{}, nil, err
	}
	req.Header.Set("User-Agent", c.userAgent)
	req.Header.Set("Accept", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return Forecast{}, nil, fmt.Errorf("memanggil BMKG: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		// Kuras sedikit body supaya koneksi bisa dipakai ulang.
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		return Forecast{}, nil, &StatusError{Code: resp.StatusCode}
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes+1))
	if err != nil {
		return Forecast{}, nil, fmt.Errorf("membaca respons BMKG: %w", err)
	}
	if len(body) > maxBodyBytes {
		return Forecast{}, nil, errors.New("respons BMKG terlalu besar")
	}

	fc, err := Parse(body)
	if err != nil {
		return Forecast{}, nil, err
	}
	if fc.Adm4 != "" && fc.Adm4 != adm4 {
		return Forecast{}, nil, fmt.Errorf("BMKG mengirim prakiraan untuk %s, bukan %s", fc.Adm4, adm4)
	}
	return fc, body, nil
}

package bmkg

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestClientFetchSuccess(t *testing.T) {
	fixture := loadFixture(t)

	var gotPath, gotAdm4, gotUA string
	mux := http.NewServeMux()
	// Meniru BMKG: endpoint lama dialihkan ke alamat baru.
	mux.HandleFunc("/publik/prakiraan-cuaca", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/publik/cuaca/"+r.URL.Query().Get("adm4"), http.StatusMovedPermanently)
	})
	mux.HandleFunc("/publik/cuaca/", func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAdm4 = strings.TrimPrefix(r.URL.Path, "/publik/cuaca/")
		gotUA = r.Header.Get("User-Agent")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(fixture)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := NewClient(srv.URL+"/publik/prakiraan-cuaca", time.Second)
	fc, raw, err := c.Fetch(context.Background(), "31.75.03.1001")
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if gotPath != "/publik/cuaca/31.75.03.1001" || gotAdm4 != "31.75.03.1001" {
		t.Errorf("redirect tidak diikuti dengan benar: path %q", gotPath)
	}
	if gotUA != DefaultUserAgent {
		t.Errorf("User-Agent setelah redirect = %q, ingin %q", gotUA, DefaultUserAgent)
	}
	if len(fc.Slots) != 6 {
		t.Errorf("jumlah slot = %d, ingin 6", len(fc.Slots))
	}
	if string(raw) != string(fixture) {
		t.Error("body mentah tidak sama dengan respons")
	}
}

func TestClientFetchErrors(t *testing.T) {
	fixture := loadFixture(t)

	tests := []struct {
		name    string
		adm4    string
		handler http.HandlerFunc
		check   func(t *testing.T, err error)
	}{
		{
			name: "5xx",
			adm4: "31.75.03.1001",
			handler: func(w http.ResponseWriter, r *http.Request) {
				http.Error(w, "gateway", http.StatusBadGateway)
			},
			check: func(t *testing.T, err error) {
				var se *StatusError
				if !errors.As(err, &se) || se.Code != http.StatusBadGateway {
					t.Errorf("galat = %v, ingin StatusError 502", err)
				}
			},
		},
		{
			name: "403 dari Cloudflare",
			adm4: "31.75.03.1001",
			handler: func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(`{"status": 403, "message": "Forbidden"}`))
			},
			check: func(t *testing.T, err error) {
				var se *StatusError
				if !errors.As(err, &se) || se.Code != http.StatusForbidden {
					t.Errorf("galat = %v, ingin StatusError 403", err)
				}
			},
		},
		{
			name: "timeout",
			adm4: "31.75.03.1001",
			handler: func(w http.ResponseWriter, r *http.Request) {
				select {
				case <-r.Context().Done():
				case <-time.After(2 * time.Second):
				}
			},
			check: func(t *testing.T, err error) {
				if err == nil || !strings.Contains(err.Error(), "memanggil BMKG") {
					t.Errorf("galat = %v, ingin galat timeout", err)
				}
			},
		},
		{
			name: "200 tetapi HTML",
			adm4: "31.75.03.1001",
			handler: func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte("<html>maintenance</html>"))
			},
			check: func(t *testing.T, err error) {
				if err == nil || !strings.Contains(err.Error(), "JSON") {
					t.Errorf("galat = %v, ingin galat JSON", err)
				}
			},
		},
		{
			name: "adm4 lain di respons",
			adm4: "31.75.03.1002",
			handler: func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write(fixture)
			},
			check: func(t *testing.T, err error) {
				if err == nil || !strings.Contains(err.Error(), "bukan 31.75.03.1002") {
					t.Errorf("galat = %v, ingin galat adm4 tidak cocok", err)
				}
			},
		},
		{
			name: "adm4 tidak valid tidak dikirim",
			adm4: "31.75.03.1001&x=1",
			handler: func(w http.ResponseWriter, r *http.Request) {
				t.Error("permintaan tidak boleh sampai ke server")
			},
			check: func(t *testing.T, err error) {
				if err == nil || !strings.Contains(err.Error(), "tidak valid") {
					t.Errorf("galat = %v, ingin galat adm4 tidak valid", err)
				}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(tt.handler)
			defer srv.Close()

			c := NewClient(srv.URL, 200*time.Millisecond)
			start := time.Now()
			_, raw, err := c.Fetch(context.Background(), tt.adm4)
			if time.Since(start) > time.Second {
				t.Errorf("Fetch terlalu lama: %v", time.Since(start))
			}
			if raw != nil {
				t.Error("body mentah harus nil saat galat")
			}
			tt.check(t, err)
		})
	}
}

func TestClientFetchContextCanceled(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(50 * time.Millisecond)
		cancel()
	}()
	_, _, err := NewClient(srv.URL, 5*time.Second).Fetch(ctx, "31.75.03.1001")
	if !errors.Is(err, context.Canceled) {
		t.Errorf("galat = %v, ingin context.Canceled", err)
	}
}

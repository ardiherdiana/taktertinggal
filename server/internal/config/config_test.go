package config

import (
	"testing"
	"time"
)

func TestLoadBMKG(t *testing.T) {
	tests := []struct {
		name         string
		interval     string
		baseURL      string
		wantInterval time.Duration
		wantErr      bool
	}{
		{"bawaan", "", "", 3 * time.Hour, false},
		{"diatur", "30m", "", 30 * time.Minute, false},
		{"dimatikan", "0", "", 0, false},
		{"terlalu sering", "1m", "", 0, true},
		{"negatif", "-1h", "", 0, true},
		{"salah ketik", "3 jam", "", 0, true},
		{"URL lain", "", "http://localhost:9000/prakiraan", 3 * time.Hour, false},
		{"URL tanpa skema", "", "api.bmkg.go.id", 0, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("BMKG_FETCH_INTERVAL", tt.interval)
			t.Setenv("BMKG_BASE_URL", tt.baseURL)

			cfg, err := Load()
			if (err != nil) != tt.wantErr {
				t.Fatalf("galat = %v, ingin galat %v", err, tt.wantErr)
			}
			if err == nil && cfg.BMKGFetchInterval != tt.wantInterval {
				t.Errorf("interval = %v, ingin %v", cfg.BMKGFetchInterval, tt.wantInterval)
			}
		})
	}
}

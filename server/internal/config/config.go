// Package config membaca pengaturan dari environment variable.
package config

import (
	"fmt"
	"net/url"
	"os"
	"time"
)

// Batas interval penjadwal BMKG. Nilainya sama dengan forecast.MinInterval
// dan forecast.DefaultInterval (tidak diimpor supaya config tetap mandiri).
const (
	defaultBMKGInterval = 3 * time.Hour
	minBMKGInterval     = 10 * time.Minute
)

type Config struct {
	Env         string
	Port        string
	DatabaseURL string

	// BMKGBaseURL adalah endpoint prakiraan BMKG. Kosong berarti bawaan klien.
	BMKGBaseURL string
	// BMKGFetchInterval adalah jarak antar-penarikan. Nol mematikan penjadwal.
	BMKGFetchInterval time.Duration
}

// Load membaca environment. Nilai yang tidak valid dilaporkan sebagai galat
// supaya salah ketik tidak diam-diam memakai nilai bawaan.
func Load() (Config, error) {
	cfg := Config{
		Env:               getenv("APP_ENV", "development"),
		Port:              getenv("PORT", "8080"),
		DatabaseURL:       getenv("DATABASE_URL", ""),
		BMKGBaseURL:       getenv("BMKG_BASE_URL", ""),
		BMKGFetchInterval: defaultBMKGInterval,
	}

	if cfg.BMKGBaseURL != "" {
		u, err := url.Parse(cfg.BMKGBaseURL)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
			return Config{}, fmt.Errorf("BMKG_BASE_URL harus berupa URL http(s) lengkap, dapat %q", cfg.BMKGBaseURL)
		}
	}

	if v := getenv("BMKG_FETCH_INTERVAL", ""); v != "" {
		d, err := time.ParseDuration(v)
		switch {
		case err != nil:
			return Config{}, fmt.Errorf("BMKG_FETCH_INTERVAL tidak valid (contoh: 3h, 30m, atau 0 untuk mematikan): %q", v)
		case d < 0, d > 0 && d < minBMKGInterval:
			return Config{}, fmt.Errorf("BMKG_FETCH_INTERVAL minimal %s, atau 0 untuk mematikan: %q", minBMKGInterval, v)
		}
		cfg.BMKGFetchInterval = d
	}

	return cfg, nil
}

func getenv(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return fallback
}

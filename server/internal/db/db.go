// Package db mengurus koneksi PostgreSQL (pgx pool) dan migrasi skema.
package db

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"
)

//go:embed migrations/*.sql
var embedded embed.FS

// Migrations berisi berkas migrasi SQL yang ikut ter-embed di binary.
func Migrations() fs.FS {
	sub, err := fs.Sub(embedded, "migrations")
	if err != nil {
		panic(err) // hanya terjadi bila pola embed di atas salah
	}
	return sub
}

// Connect membuka pool koneksi dan memastikan database bisa dihubungi.
func Connect(ctx context.Context, url string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, fmt.Errorf("DATABASE_URL tidak valid: %w", err)
	}
	cfg.MaxConnLifetime = time.Hour
	cfg.MaxConnIdleTime = 15 * time.Minute

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("membuat pool: %w", err)
	}

	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("menghubungi database: %w", err)
	}
	return pool, nil
}

// ConnectRetry mencoba Connect berulang sampai berhasil atau batas waktu
// habis. Berguna saat server dan database dinyalakan bersamaan.
func ConnectRetry(ctx context.Context, url string, wait time.Duration, logger *slog.Logger) (*pgxpool.Pool, error) {
	deadline := time.Now().Add(wait)
	for {
		pool, err := Connect(ctx, url)
		if err == nil {
			return pool, nil
		}
		if time.Now().After(deadline) {
			return nil, err
		}
		logger.Warn("database belum siap, mencoba lagi", "err", err)
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
}

// Migrator membuat goose provider di atas pool. Kunci advisory PostgreSQL
// mencegah dua instance server menjalankan migrasi yang sama bersamaan.
// Panggil Close pada provider setelah selesai.
func Migrator(pool *pgxpool.Pool, logger *slog.Logger) (*goose.Provider, error) {
	locker, err := lock.NewPostgresSessionLocker()
	if err != nil {
		return nil, err
	}
	opts := []goose.ProviderOption{goose.WithSessionLocker(locker)}
	if logger != nil {
		opts = append(opts, goose.WithSlog(logger))
	}
	return goose.NewProvider(goose.DialectPostgres, stdlib.OpenDBFromPool(pool), Migrations(), opts...)
}

// Migrate menjalankan semua migrasi yang belum diterapkan.
func Migrate(ctx context.Context, pool *pgxpool.Pool, logger *slog.Logger) error {
	p, err := Migrator(pool, logger)
	if err != nil {
		return fmt.Errorf("menyiapkan migrasi: %w", err)
	}
	defer p.Close()

	if _, err := p.Up(ctx); err != nil {
		return fmt.Errorf("menjalankan migrasi: %w", err)
	}
	return nil
}

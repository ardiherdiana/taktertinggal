// Package dbtest menyiapkan database PostgreSQL sementara untuk tes integrasi.
//
// Tes integrasi hanya berjalan bila TEST_DATABASE_URL diisi, misalnya
// postgres://taktertinggal@localhost:5432/taktertinggal_test?sslmode=disable.
// Pengguna di URL itu harus boleh CREATE DATABASE dan CREATE EXTENSION postgis.
package dbtest

import (
	"context"
	"crypto/rand"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// New membuat database kosong bernama acak, mengembalikan pool ke database
// itu, dan menghapusnya lagi setelah tes selesai. Tiap paket tes mendapat
// database sendiri, jadi aman dijalankan paralel oleh go test.
func New(t testing.TB) *pgxpool.Pool {
	t.Helper()

	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL kosong, tes integrasi database dilewati")
	}

	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatalf("TEST_DATABASE_URL tidak valid: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	admin, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatalf("menghubungi TEST_DATABASE_URL: %v", err)
	}

	name := "tt_test_" + strings.ToLower(rand.Text()[:12])
	ident := pgx.Identifier{name}.Sanitize()
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+ident); err != nil {
		_ = admin.Close(ctx)
		t.Fatalf("membuat database tes: %v", err)
	}
	// Cleanup berjalan terbalik: pool ditutup dulu, baru database dihapus.
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if _, err := admin.Exec(ctx, "DROP DATABASE IF EXISTS "+ident+" WITH (FORCE)"); err != nil {
			t.Errorf("menghapus database tes %s: %v", name, err)
		}
		_ = admin.Close(ctx)
	})

	cfg.ConnConfig.Database = name
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatalf("membuat pool tes: %v", err)
	}
	t.Cleanup(pool.Close)

	return pool
}

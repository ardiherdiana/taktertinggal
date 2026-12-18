// Perintah seed mengisi database dengan data demo Kelurahan Kampung Melayu.
//
//	DATABASE_URL=postgres://... go run ./cmd/seed          # isi bila belum ada
//	DATABASE_URL=postgres://... go run ./cmd/seed -reset   # kosongkan lalu isi ulang
//
// Migrasi dijalankan lebih dulu, jadi perintah ini bisa dipakai pada database
// yang masih kosong.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"taktertinggal/server/internal/config"
	"taktertinggal/server/internal/db"
	"taktertinggal/server/internal/seed"
)

func main() {
	reset := flag.Bool("reset", false, "kosongkan semua data aplikasi sebelum mengisi data demo (ditolak bila APP_ENV=production)")
	flag.Parse()

	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	if err := run(logger, *reset); err != nil {
		logger.Error("seed gagal", "err", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger, reset bool) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if cfg.DatabaseURL == "" {
		return errors.New("DATABASE_URL belum diisi")
	}
	if reset && cfg.Env == "production" {
		return errors.New("-reset ditolak saat APP_ENV=production")
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	pool, err := db.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	if err := db.Migrate(ctx, pool, logger); err != nil {
		return err
	}

	if reset {
		if err := seed.Reset(ctx, pool); err != nil {
			return fmt.Errorf("mengosongkan data: %w", err)
		}
		logger.Info("semua data aplikasi dikosongkan")
	}

	sum, err := seed.Run(ctx, pool)
	if errors.Is(err, seed.ErrAlreadySeeded) {
		logger.Info("data demo sudah ada, tidak ada yang diubah (pakai -reset untuk mengisi ulang)")
		return nil
	}
	if err != nil {
		return err
	}

	logger.Info("data demo Kampung Melayu terisi",
		"wilayah", sum.Regions,
		"titik_kumpul", sum.AssemblyPoints,
		"rumah_tangga", sum.Households,
		"akun", sum.Users,
		"warga_rentan", sum.VulnerableProfiles,
		"relasi_keluarga", sum.FamilyLinks,
		"item_tas_siaga", sum.GoBagItems,
		"level_awal", sum.AlertLevels,
	)
	logger.Info("semua akun demo memakai kata sandi " + seed.DemoPassword + " (khusus demo)")
	return nil
}

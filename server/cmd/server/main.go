// Server API TakTertinggal.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"taktertinggal/server/internal/alert"
	"taktertinggal/server/internal/auth"
	"taktertinggal/server/internal/bmkg"
	"taktertinggal/server/internal/config"
	"taktertinggal/server/internal/db"
	"taktertinggal/server/internal/forecast"
	"taktertinggal/server/internal/httpapi"
	"taktertinggal/server/internal/pickup"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(logger)
	cfg, err := config.Load()
	if err != nil {
		logger.Error("pengaturan tidak valid", "err", err)
		os.Exit(1)
	}

	// ctx selesai saat server menerima sinyal berhenti. Penjadwal BMKG
	// memakai ctx ini supaya ikut berhenti dengan rapi.
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// Database bersifat opsional selama pengembangan awal: tanpa DATABASE_URL
	// server tetap jalan dan /api/health melaporkan database "disabled".
	var deps httpapi.Deps
	var jobs sync.WaitGroup
	if cfg.DatabaseURL != "" {
		setupCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		pool, err := db.ConnectRetry(setupCtx, cfg.DatabaseURL, 30*time.Second, logger)
		if err == nil {
			err = db.Migrate(setupCtx, pool, logger)
		}
		cancel()
		if err != nil {
			logger.Error("database gagal disiapkan", "err", err)
			os.Exit(1)
		}
		defer pool.Close()
		logger.Info("database siap, migrasi terbaru sudah diterapkan")

		store := forecast.NewStore(pool)
		alerts := alert.NewStore(pool, store)
		deps = httpapi.Deps{
			DB:        pool,
			Forecasts: store,
			Alerts:    alerts,
			Auth:      auth.NewService(pool),
			Pickups:   pickup.NewService(pool, pickup.AlertLevel(alerts)),
		}

		if cfg.BMKGFetchInterval > 0 {
			sched := &forecast.Scheduler{
				Fetcher:    bmkg.NewClient(cfg.BMKGBaseURL, bmkg.DefaultTimeout),
				Cache:      store,
				Logger:     logger,
				Interval:   cfg.BMKGFetchInterval,
				RetryDelay: forecast.DefaultRetryDelay,
				RequestGap: forecast.DefaultRequestGap,
			}
			jobs.Go(func() { sched.Run(ctx) })
			logger.Info("penjadwal BMKG aktif", "interval", cfg.BMKGFetchInterval.String())
		} else {
			logger.Warn("penjadwal BMKG dimatikan (BMKG_FETCH_INTERVAL=0)")
		}
	} else {
		logger.Warn("DATABASE_URL kosong, server berjalan tanpa database dan tanpa penjadwal BMKG")
	}

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           httpapi.NewRouter(cfg, deps),
		ReadHeaderTimeout: 5 * time.Second,
	}

	go func() {
		logger.Info("server berjalan", "port", cfg.Port, "env", cfg.Env)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("server gagal", "err", err)
			os.Exit(1)
		}
	}()

	// Tunggu sinyal berhenti, lalu matikan server dan penjadwal dengan rapi.
	<-ctx.Done()
	stop()

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		logger.Error("gagal mematikan server", "err", err)
	}
	jobs.Wait()
	logger.Info("server berhenti")
}

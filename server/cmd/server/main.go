// Server API TakTertinggal.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"taktertinggal/server/internal/config"
	"taktertinggal/server/internal/db"
	"taktertinggal/server/internal/httpapi"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	cfg := config.Load()

	// Database bersifat opsional selama pengembangan awal: tanpa DATABASE_URL
	// server tetap jalan dan /api/health melaporkan database "disabled".
	var dbPinger httpapi.Pinger
	if cfg.DatabaseURL != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		pool, err := db.ConnectRetry(ctx, cfg.DatabaseURL, 30*time.Second, logger)
		if err == nil {
			err = db.Migrate(ctx, pool, logger)
		}
		cancel()
		if err != nil {
			logger.Error("database gagal disiapkan", "err", err)
			os.Exit(1)
		}
		defer pool.Close()
		dbPinger = pool
		logger.Info("database siap, migrasi terbaru sudah diterapkan")
	} else {
		logger.Warn("DATABASE_URL kosong, server berjalan tanpa database")
	}

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           httpapi.NewRouter(cfg, dbPinger),
		ReadHeaderTimeout: 5 * time.Second,
	}

	go func() {
		logger.Info("server berjalan", "port", cfg.Port, "env", cfg.Env)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("server gagal", "err", err)
			os.Exit(1)
		}
	}()

	// Tunggu sinyal berhenti, lalu matikan server dengan rapi.
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		logger.Error("gagal mematikan server", "err", err)
	}
	logger.Info("server berhenti")
}

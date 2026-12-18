package forecast

import (
	"context"
	"log/slog"
	"time"

	"taktertinggal/server/internal/bmkg"
)

const (
	// DefaultInterval: BMKG memperbarui prakiraan dua kali sehari, slotnya
	// per 3 jam. Menarik tiap 3 jam sudah cukup.
	DefaultInterval = 3 * time.Hour
	// MinInterval mencegah penjadwal membebani BMKG.
	MinInterval = 10 * time.Minute
	// DefaultRetryDelay: bila ada kelurahan yang gagal, putaran berikutnya
	// dimajukan supaya data tidak basi sampai 3 jam.
	DefaultRetryDelay = 15 * time.Minute
	// DefaultRequestGap adalah jeda antar-permintaan dalam satu putaran.
	// BMKG membatasi 60 permintaan per menit per IP; jeda 2 detik menjaga
	// laju jauh di bawahnya.
	DefaultRequestGap = 2 * time.Second
)

// Fetcher dipenuhi oleh *bmkg.Client.
type Fetcher interface {
	Fetch(ctx context.Context, adm4 string) (bmkg.Forecast, []byte, error)
}

// Cache dipenuhi oleh *Store.
type Cache interface {
	Targets(ctx context.Context) ([]Target, error)
	SaveSuccess(ctx context.Context, t Target, raw []byte, fc bmkg.Forecast, fetchedAt time.Time) (int64, error)
	SaveFailure(ctx context.Context, t Target, attemptAt time.Time, cause error) error
	Prune(ctx context.Context, now time.Time) error
}

// Scheduler menarik prakiraan semua kelurahan secara berkala.
type Scheduler struct {
	Fetcher    Fetcher
	Cache      Cache
	Logger     *slog.Logger
	Interval   time.Duration
	RetryDelay time.Duration
	RequestGap time.Duration
	// Now bisa diganti di tes. Nil berarti time.Now.
	Now func() time.Time
}

// Result merangkum satu putaran.
type Result struct {
	Targets int
	OK      int
	Failed  int
}

// Run menarik sekali saat dipanggil, lalu berulang tiap Interval sampai ctx
// selesai. Bila ada yang gagal, putaran berikutnya setelah RetryDelay.
func (s *Scheduler) Run(ctx context.Context) {
	interval := s.Interval
	if interval <= 0 {
		interval = DefaultInterval
	}
	retry := s.RetryDelay
	if retry <= 0 {
		retry = DefaultRetryDelay
	}

	for {
		res := s.RunOnce(ctx)
		if ctx.Err() != nil {
			return
		}
		wait := interval
		if res.Failed > 0 && retry < wait {
			wait = retry
		}
		s.logger().Info("prakiraan BMKG diperbarui",
			"kelurahan", res.Targets, "sukses", res.OK, "gagal", res.Failed, "berikutnya", wait.String())

		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

// RunOnce menarik prakiraan semua kelurahan satu kali. Kegagalan satu
// kelurahan tidak menghentikan yang lain, dan data lamanya tetap ada.
func (s *Scheduler) RunOnce(ctx context.Context) Result {
	log := s.logger()
	var res Result

	targets, err := s.Cache.Targets(ctx)
	if err != nil {
		if ctx.Err() == nil {
			log.Error("gagal membaca daftar kelurahan", "err", err)
			res.Failed = 1
		}
		return res
	}
	res.Targets = len(targets)

	gap := s.RequestGap
	if gap < 0 {
		gap = 0
	}
	for i, t := range targets {
		if i > 0 && gap > 0 {
			timer := time.NewTimer(gap)
			select {
			case <-ctx.Done():
				timer.Stop()
				return res
			case <-timer.C:
			}
		}
		if ctx.Err() != nil {
			return res
		}

		attemptAt := s.now()
		fc, raw, err := s.Fetcher.Fetch(ctx, t.Adm4)
		if err == nil {
			_, err = s.Cache.SaveSuccess(ctx, t, raw, fc, attemptAt)
		}
		if ctx.Err() != nil {
			// Server sedang berhenti: jangan catat sebagai kegagalan BMKG.
			return res
		}
		if err != nil {
			res.Failed++
			log.Warn("gagal menarik prakiraan BMKG", "adm4", t.Adm4, "err", err)
			if serr := s.Cache.SaveFailure(ctx, t, attemptAt, err); serr != nil {
				log.Error("gagal mencatat status pengambilan", "adm4", t.Adm4, "err", serr)
			}
			continue
		}
		res.OK++
	}

	if err := s.Cache.Prune(ctx, s.now()); err != nil && ctx.Err() == nil {
		log.Warn("gagal memangkas cache prakiraan", "err", err)
	}
	return res
}

func (s *Scheduler) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func (s *Scheduler) logger() *slog.Logger {
	if s.Logger != nil {
		return s.Logger
	}
	return slog.New(slog.DiscardHandler)
}

package alert

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"taktertinggal/server/internal/forecast"
)

// ErrRegionNotFound sama dengan forecast.ErrRegionNotFound supaya pemanggil
// cukup memeriksa satu galat.
var ErrRegionNotFound = forecast.ErrRegionNotFound

// Store membaca data wilayah dan level manual, lalu menjalankan Assess.
type Store struct {
	pool      *pgxpool.Pool
	forecasts *forecast.Store
}

func NewStore(pool *pgxpool.Pool, forecasts *forecast.Store) *Store {
	return &Store{pool: pool, forecasts: forecasts}
}

// Profile membaca tingkat rawan dan status zona longsor sebuah wilayah.
// RT dan RW memakai nilainya sendiri, bukan nilai kelurahan.
func (s *Store) Profile(ctx context.Context, regionID int64) (Profile, error) {
	var p Profile
	var risk string
	err := s.pool.QueryRow(ctx, `
		SELECT id, kind, name, risk_level, landslide_zone FROM regions WHERE id = $1`, regionID).
		Scan(&p.ID, &p.Kind, &p.Name, &risk, &p.LandslideZone)
	if errors.Is(err, pgx.ErrNoRows) {
		return Profile{}, ErrRegionNotFound
	}
	p.Risk = Risk(risk)
	return p, err
}

// ActiveManual mencari kenaikan manual atau simulasi yang masih berlaku
// (ManualValidity) untuk wilayah ini atau induknya. Per wilayah yang dipakai
// baris terbarunya; bila beberapa tingkat wilayah punya kenaikan, yang
// tertinggi dipakai. Nil berarti tidak ada.
func (s *Store) ActiveManual(ctx context.Context, regionID int64, now time.Time) (*Manual, error) {
	var m Manual
	var level string
	err := s.pool.QueryRow(ctx, `
		WITH RECURSIVE up AS (
			SELECT id, parent_id, 0 AS depth FROM regions WHERE id = $1
			UNION ALL
			SELECT r.id, r.parent_id, up.depth + 1
			FROM regions r JOIN up ON r.id = up.parent_id
			WHERE up.depth < 3
		), latest AS (
			SELECT DISTINCT ON (a.region_id) a.region_id, a.level, a.source, coalesce(a.reason, '') AS reason, a.effective_at
			FROM alert_levels a JOIN up ON up.id = a.region_id
			WHERE a.source <> 'computed' AND a.effective_at <= $2 AND a.effective_at > $3
			ORDER BY a.region_id, a.effective_at DESC, a.id DESC
		)
		SELECT region_id, level, source, reason, effective_at FROM latest
		ORDER BY alert_level_rank(level) DESC, effective_at DESC
		LIMIT 1`, regionID, now.UTC(), now.UTC().Add(-ManualValidity)).
		Scan(&m.RegionID, &level, &m.Source, &m.Reason, &m.EffectiveAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if m.Level, err = ParseLevel(level); err != nil {
		return nil, err
	}
	m.EffectiveAt = m.EffectiveAt.UTC()
	return &m, nil
}

// RegionAlert menghitung level siaga wilayah regionID pada waktu now.
func (s *Store) RegionAlert(ctx context.Context, regionID int64, now time.Time) (RegionAlert, error) {
	p, err := s.Profile(ctx, regionID)
	if err != nil {
		return RegionAlert{}, err
	}
	fc, err := s.forecasts.RegionForecastSince(ctx, regionID, ReadSince(now))
	if err != nil {
		return RegionAlert{}, err
	}
	manual, err := s.ActiveManual(ctx, regionID, now)
	if err != nil {
		return RegionAlert{}, err
	}
	return Assess(fc, p, manual, now), nil
}

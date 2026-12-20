// Package forecast menyimpan prakiraan BMKG di database (cache), menariknya
// secara berkala, dan merangkum curah hujan untuk mesin aturan level.
package forecast

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"taktertinggal/server/internal/bmkg"
)

const (
	// Slot lampau disimpan seminggu, arsip respons mentah sebulan.
	slotRetention = 7 * 24 * time.Hour
	rawRetention  = 30 * 24 * time.Hour

	// StaleAfter: data sukses terakhir yang lebih tua dari ini dianggap
	// basi walau pengambilan terakhir tidak tercatat gagal.
	StaleAfter = 6 * time.Hour

	maxErrorLen = 500
)

// ErrRegionNotFound berarti wilayah tidak ada atau tidak punya kelurahan.
var ErrRegionNotFound = errors.New("wilayah tidak ditemukan")

// Target adalah kelurahan yang prakiraannya ditarik.
type Target struct {
	RegionID int64
	Adm4     string
	Name     string
}

// Region adalah ringkasan satu wilayah.
type Region struct {
	ID   int64
	Kind string
	Name string
	Adm4 string // hanya terisi untuk kelurahan
}

// Status pengambilan prakiraan untuk sebuah kelurahan.
const (
	StatusFresh = "fresh" // pengambilan terakhir sukses dan belum basi
	StatusStale = "stale" // menampilkan data terakhir yang berhasil diambil
	StatusEmpty = "empty" // belum pernah berhasil mengambil data
)

// RegionForecast adalah prakiraan dari cache untuk sebuah wilayah. Wilayah
// RW dan RT memakai prakiraan kelurahan induknya.
type RegionForecast struct {
	Region    Region
	Kelurahan Region
	// FetchedAt adalah waktu sukses terakhir. Nil bila belum pernah.
	FetchedAt     *time.Time
	LastAttemptAt *time.Time
	LastFailed    bool
	AnalysisAt    *time.Time
	Slots         []bmkg.Slot
}

// Status menilai kesegaran data pada waktu now.
func (f RegionForecast) Status(now time.Time) string {
	switch {
	case f.FetchedAt == nil:
		return StatusEmpty
	case f.LastFailed || now.Sub(*f.FetchedAt) > StaleAfter:
		return StatusStale
	default:
		return StatusFresh
	}
}

// Store membaca dan menulis cache prakiraan.
type Store struct {
	pool *pgxpool.Pool
}

func NewStore(pool *pgxpool.Pool) *Store { return &Store{pool: pool} }

// Targets mengembalikan semua kelurahan yang punya kode adm4.
func (s *Store) Targets(ctx context.Context) ([]Target, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, adm4, name FROM regions
		WHERE kind = 'kelurahan' AND adm4 IS NOT NULL
		ORDER BY id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Target, error) {
		var t Target
		err := r.Scan(&t.RegionID, &t.Adm4, &t.Name)
		return t, err
	})
}

// SaveSuccess menyimpan hasil pengambilan dalam satu transaksi: arsip
// respons mentah, upsert slot, dan status sukses. Slot ke depan yang tidak
// ada lagi di respons baru dihapus supaya jumlah 24 jam tidak tercampur
// dengan prakiraan lama. Termasuk slot lama yang periodenya bertumpuk dengan
// slot pertama respons baru: BMKG pernah menggeser jam slot (01, 04, ...
// UTC pada 18 Des 2026 menjadi 00, 03, ... UTC pada 20 Des 2026), dan tanpa
// ini satu jendela 24 jam bisa berisi 9 slot.
func (s *Store) SaveSuccess(ctx context.Context, t Target, raw []byte, fc bmkg.Forecast, fetchedAt time.Time) (int64, error) {
	if len(fc.Slots) == 0 {
		return 0, bmkg.ErrNoSlots
	}
	fetchedAt = fetchedAt.UTC()

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var forecastID int64
	err = tx.QueryRow(ctx, `
		INSERT INTO bmkg_forecasts (adm4, fetched_at, raw) VALUES ($1, $2, $3::jsonb)
		RETURNING id`, t.Adm4, fetchedAt, string(raw)).Scan(&forecastID)
	if err != nil {
		return 0, fmt.Errorf("menyimpan arsip respons: %w", err)
	}

	var analysisAt *time.Time
	if !fc.AnalysisAt.IsZero() {
		a := fc.AnalysisAt.UTC()
		analysisAt = &a
	}

	times := make([]time.Time, len(fc.Slots))
	earliest := fc.Slots[0].Time.UTC()
	batch := &pgx.Batch{}
	for i, sl := range fc.Slots {
		times[i] = sl.Time.UTC()
		if times[i].Before(earliest) {
			earliest = times[i]
		}
		batch.Queue(`
			INSERT INTO forecast_slots (
				region_id, valid_at, rainfall_mm, weather_code, weather_desc, weather_desc_en,
				temperature_c, humidity_pct, wind_speed_kmh, wind_from, analysis_at,
				forecast_id, fetched_at)
			VALUES ($1, $2, $3, $4, $5, NULLIF($6, ''), $7, $8, $9, NULLIF($10, ''), $11, $12, $13)
			ON CONFLICT (region_id, valid_at) DO UPDATE SET
				rainfall_mm     = EXCLUDED.rainfall_mm,
				weather_code    = EXCLUDED.weather_code,
				weather_desc    = EXCLUDED.weather_desc,
				weather_desc_en = EXCLUDED.weather_desc_en,
				temperature_c   = EXCLUDED.temperature_c,
				humidity_pct    = EXCLUDED.humidity_pct,
				wind_speed_kmh  = EXCLUDED.wind_speed_kmh,
				wind_from       = EXCLUDED.wind_from,
				analysis_at     = EXCLUDED.analysis_at,
				forecast_id     = EXCLUDED.forecast_id,
				fetched_at      = EXCLUDED.fetched_at`,
			t.RegionID, times[i], sl.RainfallMM, sl.WeatherCode, truncate(sl.WeatherDesc, 100),
			truncate(sl.WeatherDescEN, 100), sl.TemperatureC, sl.HumidityPct, sl.WindSpeedKmh,
			truncate(sl.WindFrom, 10), analysisAt, forecastID, fetchedAt)
	}
	batch.Queue(`
		DELETE FROM forecast_slots
		WHERE region_id = $1 AND valid_at > $2 AND valid_at <> ALL ($3)`,
		t.RegionID, earliest.Add(-SlotDuration), times)
	batch.Queue(`
		INSERT INTO forecast_fetch_status (
			region_id, last_attempt_at, last_success_at, last_error, consecutive_failures, last_forecast_id)
		VALUES ($1, $2, $2, NULL, 0, $3)
		ON CONFLICT (region_id) DO UPDATE SET
			last_attempt_at      = EXCLUDED.last_attempt_at,
			last_success_at      = EXCLUDED.last_success_at,
			last_error           = NULL,
			consecutive_failures = 0,
			last_forecast_id     = EXCLUDED.last_forecast_id`,
		t.RegionID, fetchedAt, forecastID)

	if err := tx.SendBatch(ctx, batch).Close(); err != nil {
		return 0, fmt.Errorf("menyimpan slot prakiraan: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return forecastID, nil
}

// SaveFailure mencatat pengambilan yang gagal tanpa menyentuh slot yang
// sudah ada maupun waktu sukses terakhir.
func (s *Store) SaveFailure(ctx context.Context, t Target, attemptAt time.Time, cause error) error {
	msg := "galat tidak diketahui"
	if cause != nil {
		msg = truncate(cause.Error(), maxErrorLen)
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO forecast_fetch_status (region_id, last_attempt_at, last_error, consecutive_failures)
		VALUES ($1, $2, $3, 1)
		ON CONFLICT (region_id) DO UPDATE SET
			last_attempt_at      = EXCLUDED.last_attempt_at,
			last_error           = EXCLUDED.last_error,
			consecutive_failures = forecast_fetch_status.consecutive_failures + 1`,
		t.RegionID, attemptAt.UTC(), msg)
	return err
}

// Prune menghapus slot lampau dan arsip respons yang sudah melewati masa
// simpan. Riwayat level yang menunjuk arsip lama tetap ada (forecast_id
// menjadi NULL).
func (s *Store) Prune(ctx context.Context, now time.Time) error {
	if _, err := s.pool.Exec(ctx, `DELETE FROM forecast_slots WHERE valid_at < $1`, now.Add(-slotRetention)); err != nil {
		return err
	}
	_, err := s.pool.Exec(ctx, `DELETE FROM bmkg_forecasts WHERE fetched_at < $1`, now.Add(-rawRetention))
	return err
}

// kelurahanOf mencari kelurahan untuk sebuah wilayah (dirinya sendiri, atau
// induk dari RW/RT).
func (s *Store) kelurahanOf(ctx context.Context, regionID int64) (Region, Region, error) {
	var reg, kel Region
	var adm4 *string
	err := s.pool.QueryRow(ctx, `
		WITH RECURSIVE up AS (
			SELECT id, parent_id, kind, name, adm4, 0 AS depth FROM regions WHERE id = $1
			UNION ALL
			SELECT r.id, r.parent_id, r.kind, r.name, r.adm4, up.depth + 1
			FROM regions r JOIN up ON r.id = up.parent_id
			WHERE up.depth < 3
		)
		SELECT s.id, s.kind, s.name, k.id, k.name, k.adm4
		FROM up s, up k
		WHERE s.depth = 0 AND k.kind = 'kelurahan'`, regionID).
		Scan(&reg.ID, &reg.Kind, &reg.Name, &kel.ID, &kel.Name, &adm4)
	if errors.Is(err, pgx.ErrNoRows) {
		return Region{}, Region{}, ErrRegionNotFound
	}
	if err != nil {
		return Region{}, Region{}, err
	}
	kel.Kind = "kelurahan"
	if adm4 != nil {
		kel.Adm4 = *adm4
		if reg.ID == kel.ID {
			reg.Adm4 = kel.Adm4
		}
	}
	return reg, kel, nil
}

// slots membaca slot kelurahan dalam rentang [from, to).
func (s *Store) slots(ctx context.Context, kelurahanID int64, from, to time.Time) ([]bmkg.Slot, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT valid_at, rainfall_mm::float8, weather_code, weather_desc, coalesce(weather_desc_en, ''),
		       temperature_c::float8, humidity_pct::float8, wind_speed_kmh::float8, coalesce(wind_from, '')
		FROM forecast_slots
		WHERE region_id = $1 AND valid_at >= $2 AND valid_at < $3
		ORDER BY valid_at`, kelurahanID, from.UTC(), to.UTC())
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (bmkg.Slot, error) {
		var sl bmkg.Slot
		err := r.Scan(&sl.Time, &sl.RainfallMM, &sl.WeatherCode, &sl.WeatherDesc, &sl.WeatherDescEN,
			&sl.TemperatureC, &sl.HumidityPct, &sl.WindSpeedKmh, &sl.WindFrom)
		sl.Time = sl.Time.UTC()
		return sl, err
	})
}

// RegionForecast membaca prakiraan dari cache untuk wilayah regionID: slot
// yang sedang berjalan (mulai now dikurangi 3 jam) sampai slot terakhir.
func (s *Store) RegionForecast(ctx context.Context, regionID int64, now time.Time) (RegionForecast, error) {
	return s.RegionForecastSince(ctx, regionID, now.Add(-SlotDuration))
}

// RegionForecastSince sama dengan RegionForecast, tetapi slot dibaca mulai
// since. Mesin aturan level memakainya untuk ikut membaca slot lampau
// (aturan hujan lebat dua hari berturut-turut).
func (s *Store) RegionForecastSince(ctx context.Context, regionID int64, since time.Time) (RegionForecast, error) {
	reg, kel, err := s.kelurahanOf(ctx, regionID)
	if err != nil {
		return RegionForecast{}, err
	}
	out := RegionForecast{Region: reg, Kelurahan: kel}

	var lastError *string
	var analysisAt *time.Time
	err = s.pool.QueryRow(ctx, `
		SELECT fs.last_success_at, fs.last_attempt_at, fs.last_error,
		       (SELECT max(analysis_at) FROM forecast_slots WHERE forecast_id = fs.last_forecast_id)
		FROM forecast_fetch_status fs WHERE fs.region_id = $1`, kel.ID).
		Scan(&out.FetchedAt, &out.LastAttemptAt, &lastError, &analysisAt)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return RegionForecast{}, err
	}
	out.LastFailed = lastError != nil
	out.FetchedAt = utcPtr(out.FetchedAt)
	out.LastAttemptAt = utcPtr(out.LastAttemptAt)
	out.AnalysisAt = utcPtr(analysisAt)

	// Batas atas jauh di depan: BMKG hanya memberi sekitar 3 hari.
	out.Slots, err = s.slots(ctx, kel.ID, since, since.Add(14*24*time.Hour))
	if err != nil {
		return RegionForecast{}, err
	}
	return out, nil
}

// Rainfall24h merangkum prakiraan 24 jam mulai from untuk wilayah regionID
// (RW/RT memakai kelurahan induknya). Untuk level besok, isi from dengan
// pukul 00.00 WIB besok.
func (s *Store) Rainfall24h(ctx context.Context, regionID int64, from time.Time) (RainSummary, error) {
	_, kel, err := s.kelurahanOf(ctx, regionID)
	if err != nil {
		return RainSummary{}, err
	}
	slots, err := s.slots(ctx, kel.ID, from, from.Add(24*time.Hour))
	if err != nil {
		return RainSummary{}, err
	}
	return SummarizeRain(slots, from), nil
}

func utcPtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}

// truncate memotong string ke n rune.
func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

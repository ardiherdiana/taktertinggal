package forecast

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"taktertinggal/server/internal/bmkg"
	"taktertinggal/server/internal/db"
	"taktertinggal/server/internal/dbtest"
)

// setupDB membuat database tes bermigrasi berisi satu kelurahan, satu RW,
// dan satu RT. Mengembalikan id kelurahan dan RT.
func setupDB(t *testing.T) (*pgxpool.Pool, int64, int64) {
	t.Helper()
	pool := dbtest.New(t)
	ctx := context.Background()
	if err := db.Migrate(ctx, pool, nil); err != nil {
		t.Fatal(err)
	}

	var kel, rw, rt int64
	err := pool.QueryRow(ctx, `
		INSERT INTO regions (kind, code, name, adm4, risk_level)
		VALUES ('kelurahan', '31.75.03.1001', 'Kampung Melayu', '31.75.03.1001', 'high')
		RETURNING id`).Scan(&kel)
	if err == nil {
		err = pool.QueryRow(ctx, `
			INSERT INTO regions (kind, code, name, parent_id, parent_kind)
			VALUES ('rw', '31.75.03.1001.RW01', 'RW 01', $1, 'kelurahan') RETURNING id`, kel).Scan(&rw)
	}
	if err == nil {
		err = pool.QueryRow(ctx, `
			INSERT INTO regions (kind, code, name, parent_id, parent_kind)
			VALUES ('rt', '31.75.03.1001.RW01.RT001', 'RT 001', $1, 'rw') RETURNING id`, rw).Scan(&rt)
	}
	if err != nil {
		t.Fatal(err)
	}
	return pool, kel, rt
}

func countRows(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// TestSchedulerWithFixture menjalankan alur lengkap: klien BMKG sungguhan
// terhadap server httptest yang menyajikan respons asli, lalu cache di
// database. Pengambilan kedua tidak boleh menggandakan slot, dan saat BMKG
// gagal data lama tetap ada.
func TestSchedulerWithFixture(t *testing.T) {
	pool, kel, rt := setupDB(t)
	ctx := context.Background()

	fixture, err := os.ReadFile("../bmkg/testdata/prakiraan-31.75.03.1001.json")
	if err != nil {
		t.Fatal(err)
	}
	var down atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if down.Load() {
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write(fixture)
	}))
	defer srv.Close()

	now := time.Date(2026, 12, 18, 0, 50, 0, 0, time.UTC)
	store := NewStore(pool)
	sched := &Scheduler{
		Fetcher: bmkg.NewClient(srv.URL, time.Second),
		Cache:   store,
		Now:     func() time.Time { return now },
	}

	// Pengambilan pertama dan kedua.
	for i := range 2 {
		if res := sched.RunOnce(ctx); res != (Result{Targets: 1, OK: 1}) {
			t.Fatalf("putaran %d = %+v", i+1, res)
		}
		now = now.Add(time.Minute)
	}
	if n := countRows(t, pool, `SELECT count(*) FROM forecast_slots WHERE region_id = $1`, kel); n != 6 {
		t.Errorf("jumlah slot = %d, ingin 6 (tanpa duplikat)", n)
	}
	if n := countRows(t, pool, `SELECT count(*) FROM bmkg_forecasts WHERE adm4 = '31.75.03.1001'`); n != 2 {
		t.Errorf("arsip respons = %d, ingin 2", n)
	}
	okAt := now.Add(-time.Minute)

	// BMKG mati: status mencatat galat, slot dan waktu sukses tetap.
	down.Store(true)
	if res := sched.RunOnce(ctx); res != (Result{Targets: 1, Failed: 1}) {
		t.Fatalf("putaran saat BMKG mati = %+v", res)
	}
	var failures int
	var lastErr *string
	if err := pool.QueryRow(ctx, `SELECT consecutive_failures, last_error FROM forecast_fetch_status WHERE region_id = $1`, kel).
		Scan(&failures, &lastErr); err != nil {
		t.Fatal(err)
	}
	if failures != 1 || lastErr == nil || *lastErr != "BMKG membalas HTTP 503" {
		t.Errorf("status gagal = %d, %v", failures, lastErr)
	}

	// Dibaca lewat RT: memakai kelurahan induk, data lama tetap tampil.
	fc, err := store.RegionForecast(ctx, rt, now)
	if err != nil {
		t.Fatal(err)
	}
	if fc.Region.ID != rt || fc.Region.Kind != "rt" || fc.Kelurahan.ID != kel || fc.Kelurahan.Adm4 != "31.75.03.1001" {
		t.Errorf("wilayah = %+v, kelurahan = %+v", fc.Region, fc.Kelurahan)
	}
	if fc.FetchedAt == nil || !fc.FetchedAt.Equal(okAt) {
		t.Errorf("FetchedAt = %v, ingin %v (sukses terakhir)", fc.FetchedAt, okAt)
	}
	if fc.LastAttemptAt == nil || !fc.LastAttemptAt.Equal(now) || !fc.LastFailed {
		t.Errorf("LastAttemptAt = %v, LastFailed = %v", fc.LastAttemptAt, fc.LastFailed)
	}
	if got := fc.Status(now); got != StatusStale {
		t.Errorf("Status = %q, ingin stale", got)
	}
	if fc.AnalysisAt == nil || !fc.AnalysisAt.Equal(time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)) {
		t.Errorf("AnalysisAt = %v", fc.AnalysisAt)
	}
	if len(fc.Slots) != 6 || fc.Slots[1].WeatherCode != 61 || fc.Slots[1].WeatherDesc != "Hujan Ringan" {
		t.Fatalf("slot = %+v", fc.Slots)
	}
	if s := fc.Slots[0]; s.RainfallMM != nil || s.TemperatureC == nil || *s.TemperatureC != 28 || s.WindFrom != "SW" {
		t.Errorf("slot pertama = %+v", s)
	}

	// BMKG pulih: galat dibersihkan.
	down.Store(false)
	now = now.Add(time.Minute)
	sched.RunOnce(ctx)
	fc, err = store.RegionForecast(ctx, kel, now)
	if err != nil {
		t.Fatal(err)
	}
	if fc.LastFailed || fc.Status(now) != StatusFresh || fc.Region.Adm4 != "31.75.03.1001" {
		t.Errorf("setelah pulih: LastFailed = %v, status = %s", fc.LastFailed, fc.Status(now))
	}
	if n := countRows(t, pool, `SELECT consecutive_failures FROM forecast_fetch_status WHERE region_id = $1`, kel); n != 0 {
		t.Errorf("consecutive_failures = %d, ingin 0", n)
	}
}

func TestSaveSuccessUpsertAndRainfall(t *testing.T) {
	pool, kel, rt := setupDB(t)
	ctx := context.Background()
	store := NewStore(pool)
	target := Target{RegionID: kel, Adm4: "31.75.03.1001"}

	// Besok 00.00 WIB = 17.00 UTC hari ini; slot pertama 19.00 UTC.
	from := time.Date(2026, 12, 18, 17, 0, 0, 0, time.UTC)
	first := from.Add(2 * time.Hour)
	run1 := bmkg.Forecast{Adm4: target.Adm4, Slots: day(first,
		[]*float64{mm(0), mm(5), mm(10), mm(20), mm(15), mm(5), mm(0), mm(0)},
		[]int{3, 61, 63, 63, 95, 61, 3, 3})}
	// Slot ke-9 (hari berikutnya) hanya ada di pengambilan pertama.
	run1.Slots = append(run1.Slots, bmkg.Slot{Time: first.Add(8 * SlotDuration), RainfallMM: mm(50), WeatherCode: 63, WeatherDesc: "Hujan Lebat"})

	t1 := time.Date(2026, 12, 18, 1, 0, 0, 0, time.UTC)
	if _, err := store.SaveSuccess(ctx, target, []byte(`{"run":1}`), run1, t1); err != nil {
		t.Fatal(err)
	}
	sum, err := store.Rainfall24h(ctx, rt, from)
	if err != nil {
		t.Fatal(err)
	}
	if sum.TotalMM != 55 || sum.Slots != 8 || !sum.Complete() || !sum.Thunderstorm {
		t.Errorf("ringkasan pertama = %+v", sum)
	}

	// Pengambilan kedua merevisi hujan dan tidak lagi memuat slot ke-9.
	run2 := bmkg.Forecast{Adm4: target.Adm4, Slots: day(first,
		[]*float64{mm(0), mm(1), mm(1), mm(1), nil, mm(1), mm(0), mm(0)},
		[]int{3, 60, 60, 60, 3, 60, 3, 3})}
	t2 := t1.Add(3 * time.Hour)
	if _, err := store.SaveSuccess(ctx, target, []byte(`{"run":2}`), run2, t2); err != nil {
		t.Fatal(err)
	}
	if n := countRows(t, pool, `SELECT count(*) FROM forecast_slots WHERE region_id = $1`, kel); n != 8 {
		t.Errorf("jumlah slot = %d, ingin 8 (diperbarui, slot yang hilang dari prakiraan baru dihapus)", n)
	}
	sum, err = store.Rainfall24h(ctx, kel, from)
	if err != nil {
		t.Fatal(err)
	}
	want := RainSummary{From: from, To: from.Add(24 * time.Hour), Slots: 8, SlotsWithRainfall: 7,
		TotalMM: 4, MaxSlotMM: 1, SlotsEstimated: 1, RainySlots: 4, MaxWeatherCode: 60}
	if sum != want {
		t.Errorf("ringkasan kedua = %+v\ningin               %+v", sum, want)
	}

	// Respons BMKG selalu dimulai dari slot sekarang. Slot lampau (sebelum
	// slot pertama respons baru) tetap disimpan sebagai riwayat, sedangkan
	// slot setelahnya yang tidak ada di respons baru dihapus.
	later := bmkg.Forecast{Adm4: target.Adm4, Slots: []bmkg.Slot{{Time: first.Add(3 * SlotDuration), WeatherCode: 3, WeatherDesc: "Berawan"}}}
	if _, err := store.SaveSuccess(ctx, target, []byte(`{}`), later, t2.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if n := countRows(t, pool, `SELECT count(*) FROM forecast_slots WHERE region_id = $1`, kel); n != 4 {
		t.Errorf("jumlah slot = %d, ingin 4 (3 slot lampau + 1 slot baru)", n)
	}

	// BMKG menggeser jam slot satu jam lebih awal: slot lama yang periodenya
	// bertumpuk dengan slot pertama respons baru ikut dihapus, slot lampau
	// sebelum itu tetap ada.
	shifted := bmkg.Forecast{Adm4: target.Adm4, Slots: []bmkg.Slot{
		{Time: first.Add(4*SlotDuration - time.Hour), WeatherCode: 3, WeatherDesc: "Berawan"},
		{Time: first.Add(5*SlotDuration - time.Hour), WeatherCode: 3, WeatherDesc: "Berawan"},
	}}
	if _, err := store.SaveSuccess(ctx, target, []byte(`{}`), shifted, t2.Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if n := countRows(t, pool, `SELECT count(*) FROM forecast_slots WHERE region_id = $1`, kel); n != 5 {
		t.Errorf("jumlah slot setelah pergeseran jam = %d, ingin 5 (3 lampau + 2 baru)", n)
	}
	if n := countRows(t, pool, `SELECT count(*) FROM forecast_slots WHERE region_id = $1 AND valid_at = $2`, kel, first.Add(3*SlotDuration)); n != 0 {
		t.Error("slot lama yang bertumpuk dengan slot baru masih ada")
	}

	// Pemangkasan menghapus slot dan arsip yang sudah lewat masa simpan.
	if err := store.Prune(ctx, t2.Add(40*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if n := countRows(t, pool, `SELECT count(*) FROM forecast_slots`); n != 0 {
		t.Errorf("slot tersisa = %d, ingin 0", n)
	}
	if n := countRows(t, pool, `SELECT count(*) FROM bmkg_forecasts`); n != 0 {
		t.Errorf("arsip tersisa = %d, ingin 0", n)
	}
	// Status tetap menyimpan waktu sukses terakhir walau arsipnya dipangkas.
	if n := countRows(t, pool, `SELECT count(*) FROM forecast_fetch_status WHERE last_success_at IS NOT NULL AND last_forecast_id IS NULL`); n != 1 {
		t.Errorf("status setelah pemangkasan tidak sesuai (%d baris)", n)
	}
}

func TestRegionForecastEmptyAndNotFound(t *testing.T) {
	pool, kel, _ := setupDB(t)
	ctx := context.Background()
	store := NewStore(pool)

	fc, err := store.RegionForecast(ctx, kel, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if fc.FetchedAt != nil || len(fc.Slots) != 0 || fc.Status(time.Now()) != StatusEmpty {
		t.Errorf("prakiraan kosong = %+v", fc)
	}

	if _, err := store.RegionForecast(ctx, 999999, time.Now()); !errors.Is(err, ErrRegionNotFound) {
		t.Errorf("galat = %v, ingin ErrRegionNotFound", err)
	}
	if _, err := store.Rainfall24h(ctx, 999999, time.Now()); !errors.Is(err, ErrRegionNotFound) {
		t.Errorf("galat Rainfall24h = %v, ingin ErrRegionNotFound", err)
	}

	targets, err := store.Targets(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(targets) != 1 || targets[0].RegionID != kel || targets[0].Adm4 != "31.75.03.1001" {
		t.Errorf("targets = %+v (RW/RT tidak boleh ikut)", targets)
	}
}

func TestStatus(t *testing.T) {
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	ago := func(d time.Duration) *time.Time { v := now.Add(-d); return &v }
	tests := []struct {
		name string
		fc   RegionForecast
		want string
	}{
		{"belum pernah", RegionForecast{}, StatusEmpty},
		{"belum pernah, sudah dicoba", RegionForecast{LastAttemptAt: ago(0), LastFailed: true}, StatusEmpty},
		{"segar", RegionForecast{FetchedAt: ago(time.Hour)}, StatusFresh},
		{"terakhir gagal", RegionForecast{FetchedAt: ago(time.Hour), LastFailed: true}, StatusStale},
		{"terlalu lama", RegionForecast{FetchedAt: ago(StaleAfter + time.Minute)}, StatusStale},
	}
	for _, tt := range tests {
		if got := tt.fc.Status(now); got != tt.want {
			t.Errorf("%s: Status = %q, ingin %q", tt.name, got, tt.want)
		}
	}
}

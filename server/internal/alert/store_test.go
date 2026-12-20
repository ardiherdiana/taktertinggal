package alert

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"taktertinggal/server/internal/bmkg"
	"taktertinggal/server/internal/db"
	"taktertinggal/server/internal/dbtest"
	"taktertinggal/server/internal/forecast"
)

// setupDB membuat kelurahan (rawan tinggi), RW, dan RT (rawan sedang, zona
// longsor). Mengembalikan pool, id kelurahan, dan id RT.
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
		VALUES ('kelurahan', '31.75.03.1001', 'Kampung Melayu', '31.75.03.1001', 'high') RETURNING id`).Scan(&kel)
	if err == nil {
		err = pool.QueryRow(ctx, `
			INSERT INTO regions (kind, code, name, parent_id, parent_kind, risk_level)
			VALUES ('rw', '31.75.03.1001.RW01', 'RW 01', $1, 'kelurahan', 'high') RETURNING id`, kel).Scan(&rw)
	}
	if err == nil {
		err = pool.QueryRow(ctx, `
			INSERT INTO regions (kind, code, name, parent_id, parent_kind, risk_level, landslide_zone)
			VALUES ('rt', '31.75.03.1001.RW01.RT001', 'RT 001', $1, 'rw', 'medium', true) RETURNING id`, rw).Scan(&rt)
	}
	if err != nil {
		t.Fatal(err)
	}
	return pool, kel, rt
}

func TestStoreRegionAlert(t *testing.T) {
	pool, kel, rt := setupDB(t)
	ctx := context.Background()
	fcStore := forecast.NewStore(pool)
	store := NewStore(pool, fcStore)
	now := time.Date(2026, 12, 21, 3, 30, 0, 0, time.UTC)

	if _, err := store.RegionAlert(ctx, 9999, now); !errors.Is(err, ErrRegionNotFound) {
		t.Fatalf("wilayah tidak ada: galat = %v", err)
	}

	// Tanpa prakiraan: Normal.
	a, err := store.RegionAlert(ctx, rt, now)
	if err != nil {
		t.Fatal(err)
	}
	if a.Current.Result.Level != Normal || a.Profile.Risk != RiskMedium || !a.Profile.LandslideZone {
		t.Errorf("tanpa prakiraan: level %s, profil %+v", a.Current.Result.Level, a.Profile)
	}

	// Dua pengambilan: kemarin (slot lampau tetap tersimpan) dan hari ini.
	target := forecast.Target{RegionID: kel, Adm4: "31.75.03.1001"}
	yesterday := slotsUntil(time.Date(2026, 12, 19, 19, 0, 0, 0, time.UTC),
		time.Date(2026, 12, 22, 1, 0, 0, 0, time.UTC), time.Date(2026, 12, 21, 1, 0, 0, 0, time.UTC))
	today := slotsUntil(time.Date(2026, 12, 21, 1, 0, 0, 0, time.UTC),
		time.Date(2026, 12, 22, 1, 0, 0, 0, time.UTC), time.Date(2026, 12, 24, 1, 0, 0, 0, time.UTC))
	for i, run := range [][]bmkg.Slot{yesterday, today} {
		at := now.Add(time.Duration(i-1) * 24 * time.Hour)
		if _, err := fcStore.SaveSuccess(ctx, target, []byte(`{}`), bmkg.Forecast{Adm4: target.Adm4, Slots: run}, at); err != nil {
			t.Fatal(err)
		}
	}

	a, err = store.RegionAlert(ctx, rt, now)
	if err != nil {
		t.Fatal(err)
	}
	if a.Current.Result.Level != Siaga || a.Current.Prev == nil || a.Current.Prev.RainfallMM() != 80 {
		t.Errorf("RT zona longsor: level %s, sebelumnya %+v", a.Current.Result.Level, a.Current.Prev)
	}
	if a.Forecast.Kelurahan.ID != kel || len(a.Days) != 4 {
		t.Errorf("kelurahan %d, %d hari", a.Forecast.Kelurahan.ID, len(a.Days))
	}

	// Kelurahan rawan tinggi tanpa zona longsor: 80 mm = Siaga dari matriks.
	a, err = store.RegionAlert(ctx, kel, now)
	if err != nil {
		t.Fatal(err)
	}
	if a.Current.Result.Level != Siaga || a.Current.Result.Matrix != Siaga {
		t.Errorf("kelurahan: level %s (matriks %s)", a.Current.Result.Level, a.Current.Result.Matrix)
	}
}

func TestStoreActiveManual(t *testing.T) {
	pool, kel, rt := setupDB(t)
	ctx := context.Background()
	store := NewStore(pool, forecast.NewStore(pool))
	now := time.Date(2026, 12, 21, 3, 30, 0, 0, time.UTC)

	insert := func(region int64, level, source string, at time.Time) {
		t.Helper()
		_, err := pool.Exec(ctx, `
			INSERT INTO alert_levels (region_id, level, computed_level, source, reason, effective_at)
			VALUES ($1, $2, 'normal', $3, 'uji', $4)`, region, level, source, at)
		if err != nil {
			t.Fatal(err)
		}
	}

	if m, err := store.ActiveManual(ctx, rt, now); err != nil || m != nil {
		t.Fatalf("tanpa kenaikan: %+v, %v", m, err)
	}

	// Baris hitungan dan kenaikan yang sudah lewat 24 jam diabaikan.
	insert(kel, "normal", "computed", now.Add(-time.Hour))
	insert(kel, "awas", "manual", now.Add(-25*time.Hour))
	if m, _ := store.ActiveManual(ctx, rt, now); m != nil {
		t.Fatalf("kenaikan kedaluwarsa masih dipakai: %+v", m)
	}

	// Kenaikan di kelurahan berlaku untuk RT di bawahnya.
	insert(kel, "awas", "manual", now.Add(-2*time.Hour))
	m, err := store.ActiveManual(ctx, rt, now)
	if err != nil || m == nil || m.Level != Awas || m.RegionID != kel {
		t.Fatalf("kenaikan kelurahan: %+v, %v", m, err)
	}

	// Baris terbaru per wilayah yang dipakai: RT/BPBD menurunkan kembali
	// kenaikannya sendiri menjadi Waspada.
	insert(kel, "waspada", "manual", now.Add(-time.Hour))
	if m, _ := store.ActiveManual(ctx, rt, now); m == nil || m.Level != Waspada {
		t.Fatalf("baris terbaru: %+v", m)
	}

	// Simulasi di RT lebih tinggi daripada kenaikan kelurahan: yang tertinggi dipakai.
	insert(rt, "siaga", "simulation", now.Add(-30*time.Minute))
	m, _ = store.ActiveManual(ctx, rt, now)
	if m == nil || m.Level != Siaga || m.Source != "simulation" || m.RegionID != rt {
		t.Fatalf("simulasi RT: %+v", m)
	}
	// Kelurahan tidak ikut terpengaruh kenaikan di RT.
	if m, _ := store.ActiveManual(ctx, kel, now); m == nil || m.Level != Waspada {
		t.Fatalf("kelurahan: %+v", m)
	}
	// Baris yang berlaku di masa depan belum dipakai.
	insert(rt, "awas", "manual", now.Add(time.Hour))
	if m, _ := store.ActiveManual(ctx, rt, now); m == nil || m.Level != Siaga {
		t.Fatalf("baris masa depan ikut terpakai: %+v", m)
	}

	a, err := store.RegionAlert(ctx, rt, now)
	if err != nil {
		t.Fatal(err)
	}
	if a.Current.Result.Level != Siaga || a.Current.Result.Computed != Normal || a.Manual == nil {
		t.Errorf("level dengan simulasi = %s (hitungan %s)", a.Current.Result.Level, a.Current.Result.Computed)
	}
}

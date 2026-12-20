package alert

import (
	"strings"
	"testing"
	"time"

	"taktertinggal/server/internal/bmkg"
	"taktertinggal/server/internal/forecast"
)

// slotsUntil membuat slot tiap 3 jam dari start sampai sebelum end. Slot
// sebelum heavyUntil berkode 65 (hujan lebat), sisanya 3 (berawan). tp tidak
// ada, seperti respons BMKG sejak 18 Des 2026.
func slotsUntil(start, heavyUntil, end time.Time) []bmkg.Slot {
	var out []bmkg.Slot
	for t := start; t.Before(end); t = t.Add(forecast.SlotDuration) {
		s := bmkg.Slot{Time: t, WeatherCode: 3, WeatherDesc: "Berawan"}
		if t.Before(heavyUntil) {
			s.WeatherCode, s.WeatherDesc = 65, "Hujan Lebat"
		}
		out = append(out, s)
	}
	return out
}

func TestAssess(t *testing.T) {
	// 10.30 WIB 21 Des 2026.
	now := time.Date(2026, 12, 21, 3, 30, 0, 0, time.UTC)
	fc := forecast.RegionForecast{Slots: slotsUntil(
		time.Date(2026, 12, 19, 19, 0, 0, 0, time.UTC),
		time.Date(2026, 12, 22, 1, 0, 0, 0, time.UTC),
		time.Date(2026, 12, 24, 1, 0, 0, 0, time.UTC))}
	p := Profile{ID: 3, Kind: "rt", Name: "RT 001", Risk: RiskMedium, LandslideZone: true}

	got := Assess(fc, p, nil, now)

	cur := got.Current
	if !cur.Rain.From.Equal(time.Date(2026, 12, 21, 1, 0, 0, 0, time.UTC)) {
		t.Errorf("jendela sekarang mulai %v, ingin slot 01.00 UTC yang sedang berjalan", cur.Rain.From)
	}
	// 8 slot lebat x 10 mm = 80 mm (Waspada di rawan sedang), hari
	// sebelumnya juga 80 mm di zona longsor: naik ke Siaga.
	if cur.Rain.RainfallMM() != 80 || !cur.Rain.Estimated() || cur.Prev == nil || cur.Prev.RainfallMM() != 80 {
		t.Errorf("hujan sekarang = %+v, sebelumnya = %+v", cur.Rain, cur.Prev)
	}
	if cur.Result.Matrix != Waspada || cur.Result.Level != Siaga {
		t.Errorf("level = %s (matriks %s), ingin Siaga (matriks Waspada)", cur.Result.Level, cur.Result.Matrix)
	}
	if len(got.Tasks) == 0 || !strings.HasPrefix(got.Tasks[0].Key, "siaga_") {
		t.Errorf("tugas = %+v, ingin tugas Siaga", got.Tasks)
	}

	wantDays := []struct {
		date  string
		mm    float64
		level Level
		slots int
	}{
		{"2026-12-21", 80, Siaga, 8},   // lebat dua hari berturut-turut
		{"2026-12-22", 20, Waspada, 8}, // dua slot lebat, sisanya berawan
		{"2026-12-23", 0, Normal, 8},
		{"2026-12-24", 0, Normal, 2}, // ujung prakiraan
	}
	if len(got.Days) != len(wantDays) {
		t.Fatalf("jumlah hari = %d, ingin %d", len(got.Days), len(wantDays))
	}
	for i, w := range wantDays {
		d := got.Days[i]
		if d.Date != w.date || d.Rain.RainfallMM() != w.mm || d.Result.Level != w.level || d.Rain.Slots != w.slots {
			t.Errorf("hari %d = %s %v mm %s (%d slot), ingin %s %v mm %s (%d slot)",
				i, d.Date, d.Rain.RainfallMM(), d.Result.Level, d.Rain.Slots, w.date, w.mm, w.level, w.slots)
		}
	}

	// Kenaikan manual hanya mengubah level sekarang, bukan perkiraan per hari.
	m := &Manual{RegionID: 1, Level: Awas, Source: "manual", Reason: "Air kali naik", EffectiveAt: now.Add(-time.Hour)}
	got = Assess(fc, p, m, now)
	if got.Current.Result.Level != Awas || got.Current.Result.Computed != Siaga {
		t.Errorf("level dengan manual = %s (hitungan %s)", got.Current.Result.Level, got.Current.Result.Computed)
	}
	if !strings.HasPrefix(got.Tasks[0].Key, "awas_") {
		t.Errorf("tugas harus mengikuti level berlaku, dapat %+v", got.Tasks[0])
	}
	if got.Days[0].Result.Level != Siaga {
		t.Errorf("perkiraan hari ini = %s, ingin tetap Siaga", got.Days[0].Result.Level)
	}
}

func TestAssessWithoutForecast(t *testing.T) {
	now := time.Date(2026, 12, 21, 3, 30, 0, 0, time.UTC)
	got := Assess(forecast.RegionForecast{}, Profile{Risk: RiskHigh}, nil, now)
	if got.Current.Result.Level != Normal || len(got.Days) != 0 {
		t.Errorf("tanpa prakiraan: level %s, %d hari", got.Current.Result.Level, len(got.Days))
	}
	if got.Current.Result.Reasons[0].Code != ReasonNoForecast {
		t.Errorf("alasan = %+v", got.Current.Result.Reasons)
	}
	if !got.Current.Rain.From.Equal(now) {
		t.Errorf("jendela tanpa slot harus mulai now, dapat %v", got.Current.Rain.From)
	}
}

func TestReadSince(t *testing.T) {
	// 01.00 WIB: 24 jam sebelum jendela (yang mulai sekitar 3 jam lalu) lebih
	// awal daripada awal hari kemarin.
	early := time.Date(2026, 12, 20, 18, 0, 0, 0, time.UTC)
	if got, want := ReadSince(early), early.Add(-27*time.Hour); !got.Equal(want) {
		t.Errorf("ReadSince(01.00 WIB) = %v, ingin %v", got, want)
	}
	// 20.00 WIB: awal hari kemarin lebih awal.
	late := time.Date(2026, 12, 21, 13, 0, 0, 0, time.UTC)
	if got, want := ReadSince(late), time.Date(2026, 12, 19, 17, 0, 0, 0, time.UTC); !got.Equal(want) {
		t.Errorf("ReadSince(20.00 WIB) = %v, ingin %v", got, want)
	}
}

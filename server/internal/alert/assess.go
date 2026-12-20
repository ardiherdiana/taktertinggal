package alert

import (
	"time"

	"taktertinggal/server/internal/forecast"
)

// WIB dipakai untuk membagi prakiraan per hari kalender warga.
var WIB = time.FixedZone("WIB", 7*60*60)

// ManualValidity adalah masa berlaku kenaikan manual RT/BPBD atau mode
// simulasi. Setelah lewat, level kembali ke hasil hitungan.
const ManualValidity = 24 * time.Hour

// Profile adalah data wilayah yang dipakai aturan level.
type Profile struct {
	ID            int64
	Kind          string
	Name          string
	Risk          Risk
	LandslideZone bool
}

// Manual adalah level yang ditetapkan RT/BPBD (source "manual") atau mode
// simulasi (source "simulation") dan masih berlaku.
type Manual struct {
	RegionID    int64
	Level       Level
	Source      string
	Reason      string
	EffectiveAt time.Time
}

// Window adalah hasil aturan untuk satu jendela 24 jam.
type Window struct {
	Rain forecast.RainSummary
	// Prev adalah ringkasan 24 jam sebelum jendela. Nil bila tidak ada slot.
	Prev   *forecast.RainSummary
	Result Result
}

// Day adalah perkiraan level untuk satu hari kalender WIB.
type Day struct {
	// Date dalam format YYYY-MM-DD (WIB).
	Date string
	Window
}

// RegionAlert adalah level siaga sebuah wilayah beserta penjelasannya.
type RegionAlert struct {
	Profile  Profile
	Forecast forecast.RegionForecast
	Manual   *Manual
	// Current adalah 24 jam mulai slot prakiraan yang sedang berjalan.
	// Level yang berlaku ada di Current.Result.Level.
	Current Window
	// Days berisi perkiraan level per hari WIB (tanpa kenaikan manual).
	Days        []Day
	Tasks       []Task
	EvaluatedAt time.Time
}

// maxDays membatasi jumlah hari: BMKG memberi prakiraan sekitar 3 hari.
const maxDays = 4

// ReadSince mengembalikan waktu paling awal yang slotnya dibutuhkan Assess
// pada waktu now: 24 jam sebelum jendela sekarang dan sebelum awal hari ini.
func ReadSince(now time.Time) time.Time {
	a := now.Add(-forecast.SlotDuration - 24*time.Hour)
	if b := startOfDay(now).Add(-24 * time.Hour); b.Before(a) {
		a = b
	}
	return a.UTC()
}

// Assess menghitung level siaga dari prakiraan yang sudah dibaca. fc harus
// memuat slot mulai ReadSince(now) supaya aturan dua hari bisa dihitung.
func Assess(fc forecast.RegionForecast, p Profile, manual *Manual, now time.Time) RegionAlert {
	now = now.UTC()
	out := RegionAlert{Profile: p, Forecast: fc, Manual: manual, EvaluatedAt: now}

	// Jendela sekarang dimulai dari slot yang sedang berjalan, sama dengan
	// next_24h di GET /api/regions/{id}/forecast.
	from := now
	for _, s := range fc.Slots {
		if !s.Time.Before(now.Add(-forecast.SlotDuration)) {
			from = s.Time
			break
		}
	}
	var manualLevel *Level
	var manualReason string
	if manual != nil {
		manualLevel, manualReason = &manual.Level, manual.Reason
	}
	out.Current = evaluateWindow(fc, p, from, manualLevel, manualReason)
	out.Tasks = Tasks(out.Current.Result.Level)

	for d := startOfDay(now); len(out.Days) < maxDays; d = d.AddDate(0, 0, 1) {
		w := evaluateWindow(fc, p, d.UTC(), nil, "")
		if w.Rain.Slots == 0 {
			break
		}
		out.Days = append(out.Days, Day{Date: d.Format(time.DateOnly), Window: w})
	}
	return out
}

func evaluateWindow(fc forecast.RegionForecast, p Profile, from time.Time, manual *Level, manualReason string) Window {
	w := Window{Rain: forecast.SummarizeRain(fc.Slots, from)}
	in := Input{
		RainfallMM:    w.Rain.RainfallMM(),
		RainEstimated: w.Rain.Estimated(),
		HasForecast:   w.Rain.Slots > 0,
		Thunderstorm:  w.Rain.Thunderstorm,
		Risk:          p.Risk,
		LandslideZone: p.LandslideZone,
		Manual:        manual,
		ManualReason:  manualReason,
	}
	if prev := forecast.SummarizeRain(fc.Slots, from.Add(-24*time.Hour)); prev.Slots > 0 {
		w.Prev = &prev
		mm := prev.RainfallMM()
		in.PrevDayRainfallMM = &mm
	}
	w.Result = Evaluate(in)
	return w
}

func startOfDay(t time.Time) time.Time {
	l := t.In(WIB)
	return time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, WIB)
}

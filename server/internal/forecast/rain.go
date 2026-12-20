package forecast

import (
	"math"
	"time"

	"taktertinggal/server/internal/bmkg"
)

const (
	// SlotDuration adalah jarak antar-slot prakiraan BMKG.
	SlotDuration = 3 * time.Hour
	// SlotsPerDay adalah jumlah slot dalam jendela 24 jam.
	SlotsPerDay = int(24 * time.Hour / SlotDuration)
)

// RainSummary merangkum prakiraan dalam jendela 24 jam [From, To). Mesin
// aturan level memakai RainfallMM bersama tingkat rawan wilayah.
type RainSummary struct {
	From time.Time
	To   time.Time
	// Slots adalah jumlah slot prakiraan di dalam jendela.
	Slots int
	// SlotsWithRainfall adalah jumlah slot yang punya nilai tp.
	SlotsWithRainfall int
	// TotalMM adalah jumlah tp dari slot yang punya nilai. Bila
	// SlotsWithRainfall nol, nilainya 0 tetapi tidak berarti "tidak hujan".
	TotalMM float64
	// MaxSlotMM adalah tp terbesar dalam satu slot.
	MaxSlotMM float64
	// SlotsEstimated adalah jumlah slot tanpa tp yang curah hujannya
	// diperkirakan dari kode cuaca (lihat EstimateMM).
	SlotsEstimated int
	// EstimatedMM adalah jumlah perkiraan dari slot-slot tersebut.
	EstimatedMM float64
	// RainySlots adalah jumlah slot dengan kode cuaca hujan (60 ke atas).
	RainySlots int
	// Thunderstorm bernilai true bila ada slot hujan petir (95, 96, 97, 99).
	Thunderstorm bool
	// MaxWeatherCode adalah kode cuaca terbesar di jendela.
	MaxWeatherCode int
}

// Complete bernilai true bila jendela berisi 8 slot dan semuanya punya
// nilai curah hujan, sehingga TotalMM bisa dipakai apa adanya.
func (r RainSummary) Complete() bool {
	return r.Slots >= SlotsPerDay && r.SlotsWithRainfall == r.Slots
}

// HasRainfall bernilai true bila minimal satu slot punya nilai tp.
func (r RainSummary) HasRainfall() bool { return r.SlotsWithRainfall > 0 }

// RainfallMM adalah curah hujan 24 jam yang dipakai mesin aturan: tp bila
// ada, ditambah perkiraan dari kode cuaca untuk slot yang tidak punya tp.
func (r RainSummary) RainfallMM() float64 { return round1(r.TotalMM + r.EstimatedMM) }

// Estimated bernilai true bila RainfallMM memuat perkiraan dari kode cuaca.
func (r RainSummary) Estimated() bool { return r.SlotsEstimated > 0 }

// SummarizeRain menjumlahkan prakiraan yang waktunya di dalam
// [from, from+24 jam). Urutan slot tidak berpengaruh.
func SummarizeRain(slots []bmkg.Slot, from time.Time) RainSummary {
	from = from.UTC()
	sum := RainSummary{From: from, To: from.Add(24 * time.Hour)}
	for _, s := range slots {
		if s.Time.Before(sum.From) || !s.Time.Before(sum.To) {
			continue
		}
		sum.Slots++
		if s.RainfallMM != nil {
			sum.SlotsWithRainfall++
			sum.TotalMM += *s.RainfallMM
			sum.MaxSlotMM = max(sum.MaxSlotMM, *s.RainfallMM)
		} else {
			sum.SlotsEstimated++
			sum.EstimatedMM += EstimateMM(s)
		}
		if s.IsRain() {
			sum.RainySlots++
		}
		if s.IsThunderstorm() {
			sum.Thunderstorm = true
		}
		sum.MaxWeatherCode = max(sum.MaxWeatherCode, s.WeatherCode)
	}
	// Bulatkan ke 0,1 mm (presisi kolom database) supaya galat pecahan
	// float tidak menggeser hasil di batas ambang.
	sum.TotalMM = round1(sum.TotalMM)
	sum.EstimatedMM = round1(sum.EstimatedMM)
	return sum
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }

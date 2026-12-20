package forecast

import (
	"testing"
	"time"

	"taktertinggal/server/internal/bmkg"
)

func TestIntensityAndEstimate(t *testing.T) {
	tests := []struct {
		code int
		desc string
		want Intensity
		mm   float64
	}{
		// Tabel kode cuaca BMKG (bmkg.go.id/data/prakiraan-cuaca).
		{0, "Cerah", IntensityNone, 0},
		{1, "Cerah", IntensityNone, 0},
		{2, "Cerah Berawan", IntensityNone, 0},
		{3, "Berawan", IntensityNone, 0},
		{4, "Berawan Tebal", IntensityNone, 0},
		{10, "Udara Kabur", IntensityNone, 0},
		{17, "Petir", IntensityNone, 0}, // petir tanpa hujan
		{45, "Kabut/Asap", IntensityNone, 0},
		{60, "Hujan Ringan", IntensityLight, 1},
		{61, "Hujan Ringan", IntensityLight, 1},
		{63, "Hujan Sedang", IntensityModerate, 5},
		{65, "Hujan Lebat", IntensityHeavy, 10},
		{95, "Hujan Petir", IntensityThunderstorm, 10},
		{96, "Hujan Petir", IntensityThunderstorm, 10},
		{97, "Hujan Petir", IntensityThunderstorm, 10},
		{99, "Hujan Petir", IntensityThunderstorm, 10},
		// Kode di luar tabel dibaca dari deskripsinya.
		{80, "Hujan Lokal", IntensityLight, 1},
		{81, "Hujan Lebat Lokal", IntensityHeavy, 10},
		{82, "Moderate Rain", IntensityModerate, 5},
		{90, "Badai Petir", IntensityThunderstorm, 10},
		{70, "", IntensityLight, 1},
	}
	for _, tt := range tests {
		got := IntensityOf(tt.code, tt.desc)
		if got != tt.want {
			t.Errorf("IntensityOf(%d, %q) = %v, ingin %v", tt.code, tt.desc, got, tt.want)
		}
		if mm := EstimateMM(bmkg.Slot{WeatherCode: tt.code, WeatherDesc: tt.desc}); mm != tt.mm {
			t.Errorf("EstimateMM(%d) = %v, ingin %v", tt.code, mm, tt.mm)
		}
	}
}

// TestEstimateFullDayMatchesBMKGCategory memastikan sehari penuh dengan kode
// yang sama jatuh di kategori harian BMKG yang sama (SE.3/DM/XII/2024).
func TestEstimateFullDayMatchesBMKGCategory(t *testing.T) {
	from := time.Date(2026, 12, 20, 17, 0, 0, 0, time.UTC)
	tests := []struct {
		code     int
		min, max float64 // kategori harian BMKG, mm/hari
	}{
		{61, 5, 20},
		{63, 20, 50},
		{65, 50, 100},
	}
	for _, tt := range tests {
		codes := make([]int, SlotsPerDay)
		for i := range codes {
			codes[i] = tt.code
		}
		sum := SummarizeRain(day(from, nil, codes), from)
		got := sum.RainfallMM()
		if got < tt.min || got >= tt.max || !sum.Estimated() {
			t.Errorf("kode %d sehari penuh = %v mm (perkiraan %v), ingin %v sampai %v", tt.code, got, sum.Estimated(), tt.min, tt.max)
		}
	}
}

func TestSummarizeRainPrefersTP(t *testing.T) {
	from := time.Date(2026, 12, 20, 17, 0, 0, 0, time.UTC)
	// Kode hujan lebat tetapi tp ada: tp yang dipakai.
	slots := day(from, []*float64{mm(2), mm(0), nil, nil, mm(0), mm(0), mm(0), mm(0)},
		[]int{65, 65, 65, 3, 3, 3, 3, 3})
	sum := SummarizeRain(slots, from)
	if sum.TotalMM != 2 || sum.EstimatedMM != 10 || sum.SlotsEstimated != 2 || sum.RainfallMM() != 12 {
		t.Errorf("ringkasan = %+v, RainfallMM %v", sum, sum.RainfallMM())
	}
}

package forecast

import (
	"testing"
	"time"

	"taktertinggal/server/internal/bmkg"
)

func mm(v float64) *float64 { return &v }

// day membuat 8 slot per 3 jam mulai start dengan curah hujan dan kode
// cuaca yang diberikan. Nilai rain nil berarti tp tidak ada.
func day(start time.Time, rain []*float64, codes []int) []bmkg.Slot {
	out := make([]bmkg.Slot, len(codes))
	for i := range codes {
		out[i] = bmkg.Slot{Time: start.Add(time.Duration(i) * SlotDuration), WeatherCode: codes[i], WeatherDesc: "x"}
		if rain != nil {
			out[i].RainfallMM = rain[i]
		}
	}
	return out
}

func TestSummarizeRain(t *testing.T) {
	// 00.00 WIB 19 Des = 17.00 UTC 18 Des. Slot BMKG jatuh pada jam 02, 05,
	// 08, ... WIB, jadi satu hari WIB berisi 8 slot mulai 19.00 UTC.
	from := time.Date(2026, 12, 18, 17, 0, 0, 0, time.UTC)
	first := time.Date(2026, 12, 18, 19, 0, 0, 0, time.UTC)

	full := day(first,
		[]*float64{mm(0), mm(0.1), mm(0.2), mm(12.5), mm(30), mm(8.2), mm(0), mm(0)},
		[]int{3, 60, 60, 63, 95, 61, 3, 2})

	tests := []struct {
		name  string
		slots []bmkg.Slot
		want  RainSummary
		cmp   bool // Complete
	}{
		{
			name:  "satu hari penuh dengan petir",
			slots: full,
			want: RainSummary{Slots: 8, SlotsWithRainfall: 8, TotalMM: 51, MaxSlotMM: 30,
				RainySlots: 5, Thunderstorm: true, MaxWeatherCode: 95},
			cmp: true,
		},
		{
			name: "slot di luar jendela diabaikan",
			slots: append(append([]bmkg.Slot{
				{Time: from.Add(-time.Hour), RainfallMM: mm(100), WeatherCode: 97},
				{Time: from.Add(24 * time.Hour), RainfallMM: mm(100), WeatherCode: 97},
			}, full...), bmkg.Slot{Time: from.Add(25 * time.Hour), RainfallMM: mm(5), WeatherCode: 61}),
			want: RainSummary{Slots: 8, SlotsWithRainfall: 8, TotalMM: 51, MaxSlotMM: 30,
				RainySlots: 5, Thunderstorm: true, MaxWeatherCode: 95},
			cmp: true,
		},
		{
			name:  "tp tidak dikirim BMKG",
			slots: day(first, nil, []int{3, 61, 61, 3, 3, 2, 3, 3}),
			want:  RainSummary{Slots: 8, RainySlots: 2, MaxWeatherCode: 61, SlotsEstimated: 8, EstimatedMM: 2},
		},
		{
			name: "tp sebagian",
			slots: day(first,
				[]*float64{mm(1), nil, mm(2.5), nil, nil, nil, nil, nil},
				[]int{61, 61, 61, 3, 3, 3, 3, 97}),
			want: RainSummary{Slots: 8, SlotsWithRainfall: 2, TotalMM: 3.5, MaxSlotMM: 2.5,
				RainySlots: 4, Thunderstorm: true, MaxWeatherCode: 97, SlotsEstimated: 6, EstimatedMM: 11},
		},
		{
			name:  "jendela belum penuh (ujung prakiraan)",
			slots: full[:5],
			want: RainSummary{Slots: 5, SlotsWithRainfall: 5, TotalMM: 42.8, MaxSlotMM: 30,
				RainySlots: 4, Thunderstorm: true, MaxWeatherCode: 95},
		},
		{
			name: "pembulatan 0,1 mm",
			slots: day(first,
				[]*float64{mm(0.1), mm(0.2), mm(0.1), mm(0.2), mm(0.1), mm(0.2), mm(0.1), mm(0.2)},
				[]int{60, 60, 60, 60, 60, 60, 60, 60}),
			want: RainSummary{Slots: 8, SlotsWithRainfall: 8, TotalMM: 1.2, MaxSlotMM: 0.2,
				RainySlots: 8, MaxWeatherCode: 60},
			cmp: true,
		},
		{
			name: "kosong",
			want: RainSummary{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := SummarizeRain(tt.slots, from)
			tt.want.From, tt.want.To = from, from.Add(24*time.Hour)
			if got != tt.want {
				t.Errorf("ringkasan = %+v\ningin       %+v", got, tt.want)
			}
			if got.Complete() != tt.cmp {
				t.Errorf("Complete = %v, ingin %v", got.Complete(), tt.cmp)
			}
			if got.HasRainfall() != (tt.want.SlotsWithRainfall > 0) {
				t.Errorf("HasRainfall = %v", got.HasRainfall())
			}
			if want := round1(tt.want.TotalMM + tt.want.EstimatedMM); got.RainfallMM() != want {
				t.Errorf("RainfallMM = %v, ingin %v", got.RainfallMM(), want)
			}
			if got.Estimated() != (tt.want.SlotsEstimated > 0) {
				t.Errorf("Estimated = %v", got.Estimated())
			}
		})
	}
}

func TestSummarizeRainZoneAgnostic(t *testing.T) {
	// from dalam WIB harus memberi hasil yang sama dengan from dalam UTC.
	wib := time.FixedZone("WIB", 7*3600)
	from := time.Date(2026, 12, 19, 0, 0, 0, 0, wib)
	slots := day(from.UTC().Add(2*time.Hour), []*float64{mm(1), mm(1), mm(1), mm(1), mm(1), mm(1), mm(1), mm(1)},
		[]int{60, 60, 60, 60, 60, 60, 60, 60})

	got := SummarizeRain(slots, from)
	if got.From.Location() != time.UTC || !got.From.Equal(from) {
		t.Errorf("From = %v, ingin %v dalam UTC", got.From, from)
	}
	if got.TotalMM != 8 || !got.Complete() {
		t.Errorf("ringkasan = %+v", got)
	}
}

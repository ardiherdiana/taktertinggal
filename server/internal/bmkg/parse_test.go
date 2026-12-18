package bmkg

import (
	"errors"
	"os"
	"testing"
	"time"
)

// testdata/prakiraan-31.75.03.1001.json adalah respons asli BMKG untuk
// Kampung Melayu (diambil 18 Des 2026 07.49 WIB), dipangkas menjadi 6 slot.
// Respons asli saat itu tidak memuat field tp.
func loadFixture(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/prakiraan-31.75.03.1001.json")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestParseFixture(t *testing.T) {
	fc, err := Parse(loadFixture(t))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}

	if fc.Adm4 != "31.75.03.1001" || fc.Village != "Kampung Melayu" || fc.District != "Jatinegara" {
		t.Errorf("lokasi = %q %q %q", fc.Adm4, fc.Village, fc.District)
	}
	if fc.Latitude > -6.2 || fc.Latitude < -6.3 || fc.Longitude < 106.8 || fc.Longitude > 106.9 {
		t.Errorf("koordinat = %v, %v", fc.Latitude, fc.Longitude)
	}
	if want := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC); !fc.AnalysisAt.Equal(want) {
		t.Errorf("AnalysisAt = %v, ingin %v", fc.AnalysisAt, want)
	}

	wantTimes := []string{
		"2026-12-18T01:00:00Z", "2026-12-18T04:00:00Z", "2026-12-18T07:00:00Z",
		"2026-12-19T04:00:00Z", "2026-12-19T07:00:00Z", "2026-12-19T10:00:00Z",
	}
	wantCodes := []int{3, 61, 3, 2, 61, 3}
	if len(fc.Slots) != len(wantTimes) {
		t.Fatalf("jumlah slot = %d, ingin %d", len(fc.Slots), len(wantTimes))
	}
	for i, s := range fc.Slots {
		if got := s.Time.Format(time.RFC3339); got != wantTimes[i] {
			t.Errorf("slot %d waktu = %s, ingin %s", i, got, wantTimes[i])
		}
		if s.Time.Location() != time.UTC {
			t.Errorf("slot %d tidak dalam UTC", i)
		}
		if s.WeatherCode != wantCodes[i] {
			t.Errorf("slot %d kode cuaca = %d, ingin %d", i, s.WeatherCode, wantCodes[i])
		}
		if s.RainfallMM != nil {
			t.Errorf("slot %d curah hujan = %v, ingin nil (tp tidak ada di respons)", i, *s.RainfallMM)
		}
	}

	first := fc.Slots[0]
	if first.WeatherDesc != "Berawan" || first.WeatherDescEN != "Mostly Cloudy" || first.WindFrom != "SW" {
		t.Errorf("slot pertama = %+v", first)
	}
	if first.TemperatureC == nil || *first.TemperatureC != 28 {
		t.Errorf("suhu = %v, ingin 28", first.TemperatureC)
	}
	if first.HumidityPct == nil || *first.HumidityPct != 86 {
		t.Errorf("kelembapan = %v, ingin 86", first.HumidityPct)
	}
	if first.WindSpeedKmh == nil || *first.WindSpeedKmh != 4 {
		t.Errorf("kecepatan angin = %v, ingin 4", first.WindSpeedKmh)
	}
	if !fc.Slots[1].IsRain() || fc.Slots[0].IsRain() {
		t.Error("IsRain salah untuk kode 61/3")
	}
}

// Bentuk lama respons BMKG memuat tp (mm). Angka dalam string dan null juga
// harus terbaca, karena format field BMKG pernah berubah.
func TestParseRainfallVariants(t *testing.T) {
	body := `{
		"lokasi": {"adm4": "31.75.03.1001", "desa": "Kampung Melayu"},
		"data": [{
			"lokasi": {"adm4": "31.75.03.1001"},
			"cuaca": [
				[
					{"datetime": "2026-12-18T07:00:00Z", "tp": "2.5", "weather": 61, "weather_desc": "Hujan Sedang"},
					{"datetime": "2026-12-18T04:00:00Z", "tp": 12.4, "weather": 95, "weather_desc": "Hujan Petir"},
					{"utc_datetime": "2026-12-18 10:00:00", "tp": null, "weather": "3", "weather_desc": " Berawan "}
				],
				[
					{"datetime": "2026-12-18T04:00:00Z", "tp": 0, "weather": 97, "weather_desc": "Hujan Petir"}
				]
			]
		}]
	}`
	fc, err := Parse([]byte(body))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(fc.Slots) != 3 {
		t.Fatalf("jumlah slot = %d, ingin 3 (duplikat digabung)", len(fc.Slots))
	}

	// Urut naik; slot 04.00 yang muncul dua kali memakai nilai terakhir.
	s0, s1, s2 := fc.Slots[0], fc.Slots[1], fc.Slots[2]
	if s0.Time.Hour() != 4 || s1.Time.Hour() != 7 || s2.Time.Hour() != 10 {
		t.Errorf("urutan jam = %d, %d, %d", s0.Time.Hour(), s1.Time.Hour(), s2.Time.Hour())
	}
	if s0.RainfallMM == nil || *s0.RainfallMM != 0 || s0.WeatherCode != 97 || !s0.IsThunderstorm() {
		t.Errorf("slot 04.00 = %+v", s0)
	}
	if s1.RainfallMM == nil || *s1.RainfallMM != 2.5 {
		t.Errorf("tp dalam string tidak terbaca: %v", s1.RainfallMM)
	}
	if s2.RainfallMM != nil || s2.WeatherCode != 3 || s2.WeatherDesc != "Berawan" {
		t.Errorf("slot 10.00 = %+v", s2)
	}
	if !fc.AnalysisAt.IsZero() {
		t.Errorf("AnalysisAt = %v, ingin nol", fc.AnalysisAt)
	}
}

func TestParseErrors(t *testing.T) {
	tests := []struct {
		name string
		body string
		want error
	}{
		{"bukan JSON", `<html>403</html>`, nil},
		{"data kosong", `{"lokasi": {"adm4": "31.75.03.1001"}, "data": []}`, ErrNoSlots},
		{"cuaca kosong", `{"data": [{"cuaca": [[]]}]}`, ErrNoSlots},
		{"waktu rusak", `{"data": [{"cuaca": [[{"datetime": "besok", "weather": 3}]]}]}`, nil},
		{"tanpa waktu", `{"data": [{"cuaca": [[{"weather": 3}]]}]}`, nil},
		{"tanpa kode cuaca", `{"data": [{"cuaca": [[{"datetime": "2026-12-18T01:00:00Z"}]]}]}`, nil},
		{"tp negatif", `{"data": [{"cuaca": [[{"datetime": "2026-12-18T01:00:00Z", "weather": 3, "tp": -1}]]}]}`, nil},
		{"tp bukan angka", `{"data": [{"cuaca": [[{"datetime": "2026-12-18T01:00:00Z", "weather": 3, "tp": "deras"}]]}]}`, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Parse([]byte(tt.body))
			if err == nil {
				t.Fatal("ingin galat, dapat nil")
			}
			if tt.want != nil && !errors.Is(err, tt.want) {
				t.Errorf("galat = %v, ingin %v", err, tt.want)
			}
		})
	}
}

func TestValidAdm4(t *testing.T) {
	for code, want := range map[string]bool{
		"31.75.03.1001":         true,
		"31.75.03.100":          false,
		"31.75.03.1001&adm4=1":  false,
		"31.75.03.1001.RW01":    false,
		"":                      false,
		"aa.bb.cc.dddd":         false,
		"31.75.03.1001\n":       false,
		"3175031001":            false,
		"31.75.03.1001 ":        false,
		"31.75.03.1001;DROP--":  false,
		"31.75.03.1001?x=1":     false,
		"31.75.03.1001#":        false,
		"31.75.03.1001/../../x": false,
	} {
		if got := ValidAdm4(code); got != want {
			t.Errorf("ValidAdm4(%q) = %v, ingin %v", code, got, want)
		}
	}
}

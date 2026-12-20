// Package bmkg mengambil dan membaca prakiraan cuaca BMKG per kelurahan (adm4).
//
// Sumber data: https://api.bmkg.go.id/publik/prakiraan-cuaca?adm4=<kode>.
// Endpoint ini dialihkan (301) ke www.bmkg.go.id/publik/cuaca/<kode>, jadi
// klien harus mengikuti redirect. Prakiraan berisi slot per 3 jam untuk
// sekitar 3 hari ke depan. Tampilan yang memakai data ini wajib menyebut
// BMKG sebagai sumber.
package bmkg

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Kode cuaca BMKG. Tabel resmi ada di https://www.bmkg.go.id/data/prakiraan-cuaca
// (dicek 21 Des 2026): 0-1 Cerah, 2 Cerah Berawan, 3 Berawan, 4 Berawan
// Tebal, 10 Udara Kabur, 17 Petir (tanpa hujan), 45 Kabut/Asap, 60 dan 61
// Hujan Ringan, 63 Hujan Sedang, 65 Hujan Lebat, 95, 96, dan 99 Hujan Petir.
const (
	WeatherLightRain    = 60
	WeatherLightRain2   = 61
	WeatherModerateRain = 63
	WeatherHeavyRain    = 65
	// Hujan petir. Aturan level memakainya sebagai batas bawah Waspada.
	WeatherThunderstorm = 95
	// 97 tidak ada di tabel BMKG saat ini, tetapi tercantum di dokumentasi
	// lama dan dokumen konsep, jadi tetap dianggap hujan petir.
	WeatherThunderstormHeavy = 97
)

var adm4Pattern = regexp.MustCompile(`^[0-9]{2}\.[0-9]{2}\.[0-9]{2}\.[0-9]{4}$`)

// ValidAdm4 bernilai true bila kode berformat adm4 BMKG, misalnya 31.75.03.1001.
func ValidAdm4(code string) bool { return adm4Pattern.MatchString(code) }

// Slot adalah satu prakiraan 3 jam.
type Slot struct {
	// Time adalah waktu prakiraan dalam UTC.
	Time time.Time
	// RainfallMM berasal dari field tp (curah hujan, mm). Nil bila BMKG tidak
	// mengirimnya: sejak Des 2026 field ini tidak selalu ada di respons.
	RainfallMM    *float64
	WeatherCode   int
	WeatherDesc   string
	WeatherDescEN string
	TemperatureC  *float64
	HumidityPct   *float64
	WindSpeedKmh  *float64
	// WindFrom adalah arah asal angin (field wd), misalnya "SW".
	WindFrom string
}

// IsThunderstorm bernilai true untuk kode cuaca hujan petir (95, 96, 97, 99).
// Kode 17 (petir tanpa hujan) tidak termasuk.
func (s Slot) IsThunderstorm() bool { return IsThunderstormCode(s.WeatherCode) }

// IsThunderstormCode bernilai true untuk kode cuaca hujan petir.
func IsThunderstormCode(code int) bool {
	switch code {
	case WeatherThunderstorm, 96, WeatherThunderstormHeavy, 99:
		return true
	}
	return false
}

// IsRain bernilai true untuk semua kode cuaca hujan (60 ke atas: hujan
// ringan sampai hujan petir).
func (s Slot) IsRain() bool { return s.WeatherCode >= 60 }

// Forecast adalah prakiraan satu kelurahan yang sudah dibaca.
type Forecast struct {
	Adm4      string
	Village   string // desa/kelurahan
	District  string // kecamatan
	City      string // kota/kabupaten
	Province  string
	Latitude  float64
	Longitude float64
	// AnalysisAt adalah waktu analisis model BMKG (UTC). Nol bila tidak ada.
	AnalysisAt time.Time
	// Slots urut naik menurut waktu, tanpa duplikat.
	Slots []Slot
}

// ErrNoSlots berarti respons terbaca tetapi tidak berisi prakiraan.
var ErrNoSlots = errors.New("respons BMKG tidak berisi prakiraan")

// Bentuk JSON respons BMKG. Hanya field yang dipakai yang didefinisikan.
type rawResponse struct {
	Lokasi rawLocation `json:"lokasi"`
	Data   []struct {
		Lokasi rawLocation `json:"lokasi"`
		Cuaca  [][]rawSlot `json:"cuaca"` // dikelompokkan per hari (waktu lokal)
	} `json:"data"`
}

type rawLocation struct {
	Adm4      string `json:"adm4"`
	Desa      string `json:"desa"`
	Kecamatan string `json:"kecamatan"`
	KotKab    string `json:"kotkab"`
	Provinsi  string `json:"provinsi"`
	Lat       number `json:"lat"`
	Lon       number `json:"lon"`
}

type rawSlot struct {
	Datetime      string `json:"datetime"`     // ISO 8601 UTC, mis. 2026-12-18T01:00:00Z
	UTCDatetime   string `json:"utc_datetime"` // cadangan, mis. 2026-12-18 01:00:00
	AnalysisDate  string `json:"analysis_date"`
	TP            number `json:"tp"`
	Weather       number `json:"weather"`
	WeatherDesc   string `json:"weather_desc"`
	WeatherDescEN string `json:"weather_desc_en"`
	T             number `json:"t"`
	HU            number `json:"hu"`
	WS            number `json:"ws"`
	WD            string `json:"wd"`
}

// Parse membaca respons JSON prakiraan BMKG.
func Parse(body []byte) (Forecast, error) {
	var raw rawResponse
	if err := json.Unmarshal(body, &raw); err != nil {
		return Forecast{}, fmt.Errorf("membaca JSON BMKG: %w", err)
	}

	if len(raw.Data) == 0 {
		return Forecast{}, ErrNoSlots
	}
	// Satu permintaan adm4 menghasilkan satu entri data. Ambil entri yang
	// adm4-nya cocok dengan lokasi utama, atau entri pertama.
	entry := raw.Data[0]
	for _, d := range raw.Data {
		if raw.Lokasi.Adm4 != "" && d.Lokasi.Adm4 == raw.Lokasi.Adm4 {
			entry = d
			break
		}
	}

	loc := raw.Lokasi
	if loc.Adm4 == "" {
		loc = entry.Lokasi
	}
	fc := Forecast{
		Adm4:      loc.Adm4,
		Village:   loc.Desa,
		District:  loc.Kecamatan,
		City:      loc.KotKab,
		Province:  loc.Provinsi,
		Latitude:  loc.Lat.value(),
		Longitude: loc.Lon.value(),
	}

	seen := make(map[time.Time]int)
	for _, day := range entry.Cuaca {
		for _, rs := range day {
			t, err := parseTime(rs.Datetime, rs.UTCDatetime)
			if err != nil {
				return Forecast{}, err
			}
			if !rs.Weather.ok {
				return Forecast{}, fmt.Errorf("slot %s tanpa kode cuaca", t.Format(time.RFC3339))
			}
			if a, err := parseAnalysis(rs.AnalysisDate); err == nil && a.After(fc.AnalysisAt) {
				fc.AnalysisAt = a
			}

			s := Slot{
				Time:          t,
				RainfallMM:    rs.TP.ptr(),
				WeatherCode:   int(rs.Weather.v),
				WeatherDesc:   strings.TrimSpace(rs.WeatherDesc),
				WeatherDescEN: strings.TrimSpace(rs.WeatherDescEN),
				TemperatureC:  rs.T.ptr(),
				HumidityPct:   rs.HU.ptr(),
				WindSpeedKmh:  rs.WS.ptr(),
				WindFrom:      strings.TrimSpace(rs.WD),
			}
			if s.RainfallMM != nil && *s.RainfallMM < 0 {
				return Forecast{}, fmt.Errorf("slot %s: curah hujan negatif", t.Format(time.RFC3339))
			}
			// Waktu yang sama muncul dua kali: pakai yang terakhir.
			if i, ok := seen[t]; ok {
				fc.Slots[i] = s
				continue
			}
			seen[t] = len(fc.Slots)
			fc.Slots = append(fc.Slots, s)
		}
	}
	if len(fc.Slots) == 0 {
		return Forecast{}, ErrNoSlots
	}
	sort.Slice(fc.Slots, func(i, j int) bool { return fc.Slots[i].Time.Before(fc.Slots[j].Time) })
	return fc, nil
}

// parseTime membaca waktu slot. Field datetime (RFC 3339) diutamakan,
// utc_datetime dipakai bila datetime kosong.
func parseTime(iso, utc string) (time.Time, error) {
	if iso != "" {
		t, err := time.Parse(time.RFC3339, iso)
		if err != nil {
			return time.Time{}, fmt.Errorf("waktu slot %q tidak valid: %w", iso, err)
		}
		return t.UTC(), nil
	}
	if utc != "" {
		t, err := time.ParseInLocation(time.DateTime, utc, time.UTC)
		if err != nil {
			return time.Time{}, fmt.Errorf("waktu slot %q tidak valid: %w", utc, err)
		}
		return t, nil
	}
	return time.Time{}, errors.New("slot tanpa waktu")
}

// parseAnalysis membaca analysis_date. BMKG menulisnya tanpa zona waktu;
// nilainya jam model (00 atau 12), jadi dianggap UTC.
func parseAnalysis(s string) (time.Time, error) {
	if s == "" {
		return time.Time{}, errors.New("kosong")
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.UTC(), nil
	}
	return time.ParseInLocation("2006-01-02T15:04:05", s, time.UTC)
}

// number menerima angka JSON, angka dalam string, atau null. BMKG pernah
// mengubah bentuk field, jadi pembacaannya sengaja longgar.
type number struct {
	v  float64
	ok bool
}

func (n *number) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	if s == "null" {
		*n = number{}
		return nil
	}
	if strings.HasPrefix(s, `"`) {
		unq, err := strconv.Unquote(s)
		if err != nil {
			return err
		}
		s = strings.TrimSpace(unq)
		if s == "" || s == "-" {
			*n = number{}
			return nil
		}
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return fmt.Errorf("angka tidak valid %q", s)
	}
	*n = number{v: v, ok: true}
	return nil
}

func (n number) ptr() *float64 {
	if !n.ok {
		return nil
	}
	v := n.v
	return &v
}

func (n number) value() float64 { return n.v }

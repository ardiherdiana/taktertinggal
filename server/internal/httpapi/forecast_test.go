package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"taktertinggal/server/internal/bmkg"
	"taktertinggal/server/internal/config"
	"taktertinggal/server/internal/forecast"
)

type fakeForecasts struct {
	fc     forecast.RegionForecast
	err    error
	gotID  int64
	called bool
}

func (f *fakeForecasts) RegionForecast(_ context.Context, id int64, _ time.Time) (forecast.RegionForecast, error) {
	f.called, f.gotID = true, id
	return f.fc, f.err
}

func ptr[T any](v T) *T { return &v }

func TestRegionForecastOK(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	fetched := now.Add(-30 * time.Minute)
	first := now.Add(-time.Hour)

	slots := make([]bmkg.Slot, 9)
	for i := range slots {
		slots[i] = bmkg.Slot{Time: first.Add(time.Duration(i) * 3 * time.Hour), WeatherCode: 3, WeatherDesc: "Berawan"}
	}
	slots[1] = bmkg.Slot{Time: slots[1].Time, RainfallMM: ptr(12.5), WeatherCode: 95, WeatherDesc: "Hujan Petir",
		WeatherDescEN: "Thunderstorm", TemperatureC: ptr(27.0), HumidityPct: ptr(90.0), WindSpeedKmh: ptr(8.4), WindFrom: "NW"}

	fake := &fakeForecasts{fc: forecast.RegionForecast{
		Region:        forecast.Region{ID: 7, Kind: "rt", Name: "RT 001"},
		Kelurahan:     forecast.Region{ID: 1, Kind: "kelurahan", Name: "Kampung Melayu", Adm4: "31.75.03.1001"},
		FetchedAt:     &fetched,
		LastAttemptAt: &fetched,
		Slots:         slots,
	}}

	router := NewRouter(config.Config{Env: "test"}, Deps{Forecasts: fake})
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/regions/7/forecast", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status HTTP = %d, body %s", rec.Code, rec.Body)
	}
	if fake.gotID != 7 {
		t.Errorf("id yang diteruskan = %d, ingin 7", fake.gotID)
	}

	var body struct {
		Region    map[string]any `json:"region"`
		Kelurahan map[string]any `json:"kelurahan"`
		Source    string         `json:"source"`
		Status    string         `json:"status"`
		FetchedAt *string        `json:"fetched_at"`
		Analysis  *string        `json:"analysis_at"`
		Next24h   struct {
			From         string  `json:"from"`
			Total        float64 `json:"total_rainfall_mm"`
			Rainfall     float64 `json:"rainfall_mm"`
			Estimated    bool    `json:"rain_estimated"`
			EstSlots     int     `json:"estimated_slots"`
			Slots        int     `json:"slots"`
			WithRainfall int     `json:"slots_with_rainfall"`
			Thunderstorm bool    `json:"thunderstorm"`
			Complete     bool    `json:"complete"`
		} `json:"next_24h"`
		Slots []map[string]any `json:"slots"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}

	if body.Source != "BMKG" || body.Status != forecast.StatusFresh {
		t.Errorf("source = %q, status = %q", body.Source, body.Status)
	}
	if body.Region["kind"] != "rt" || body.Kelurahan["adm4"] != "31.75.03.1001" {
		t.Errorf("region = %v, kelurahan = %v", body.Region, body.Kelurahan)
	}
	if _, ok := body.Region["adm4"]; ok {
		t.Error("adm4 RT harus dihilangkan")
	}
	if body.FetchedAt == nil || *body.FetchedAt != fetched.Format(time.RFC3339) {
		t.Errorf("fetched_at = %v, ingin %s", body.FetchedAt, fetched.Format(time.RFC3339))
	}
	if body.Analysis != nil {
		t.Errorf("analysis_at = %v, ingin null", *body.Analysis)
	}
	if body.Next24h.From != first.Format(time.RFC3339) || body.Next24h.Slots != 8 ||
		body.Next24h.WithRainfall != 1 || body.Next24h.Total != 12.5 || !body.Next24h.Thunderstorm || body.Next24h.Complete {
		t.Errorf("next_24h = %+v", body.Next24h)
	}
	// Tujuh slot tanpa tp berkode Berawan: perkiraan 0 mm, tetap ditandai.
	if body.Next24h.Rainfall != 12.5 || !body.Next24h.Estimated || body.Next24h.EstSlots != 7 {
		t.Errorf("rainfall_mm/rain_estimated = %+v", body.Next24h)
	}
	if len(body.Slots) != 9 {
		t.Fatalf("jumlah slot = %d, ingin 9", len(body.Slots))
	}
	s0, s1 := body.Slots[0], body.Slots[1]
	if v, ok := s0["rainfall_mm"]; !ok || v != nil {
		t.Errorf("rainfall_mm tanpa tp harus null eksplisit, dapat %v (ada: %v)", v, ok)
	}
	if v, ok := s0["rainfall_estimate_mm"]; !ok || v != float64(0) {
		t.Errorf("rainfall_estimate_mm slot tanpa tp = %v (ada: %v), ingin 0", v, ok)
	}
	if v, ok := s1["rainfall_estimate_mm"]; !ok || v != nil {
		t.Errorf("rainfall_estimate_mm slot dengan tp harus null, dapat %v", v)
	}
	if s1["rainfall_mm"] != 12.5 || s1["weather_code"] != float64(95) || s1["wind_from"] != "NW" ||
		s1["time"] != slots[1].Time.Format(time.RFC3339) {
		t.Errorf("slot kedua = %v", s1)
	}
}

func TestRegionForecastErrors(t *testing.T) {
	tests := []struct {
		name     string
		path     string
		reader   ForecastReader
		wantCode int
		wantErr  string
	}{
		{"tanpa database", "/api/regions/1/forecast", nil, http.StatusServiceUnavailable, "database_disabled"},
		{"id bukan angka", "/api/regions/abc/forecast", &fakeForecasts{}, http.StatusBadRequest, "invalid_region_id"},
		{"id nol", "/api/regions/0/forecast", &fakeForecasts{}, http.StatusBadRequest, "invalid_region_id"},
		{"tidak ada", "/api/regions/99/forecast", &fakeForecasts{err: forecast.ErrRegionNotFound}, http.StatusNotFound, "region_not_found"},
		{"galat database", "/api/regions/1/forecast", &fakeForecasts{err: errors.New("koneksi putus")}, http.StatusInternalServerError, "internal_error"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			router := NewRouter(config.Config{Env: "test"}, Deps{Forecasts: tt.reader})
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tt.path, nil))

			if rec.Code != tt.wantCode {
				t.Fatalf("status HTTP = %d, ingin %d", rec.Code, tt.wantCode)
			}
			var body errorBody
			if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			if body.Error != tt.wantErr || body.Message == "" {
				t.Errorf("galat = %+v, ingin kode %q", body, tt.wantErr)
			}
		})
	}
}

func TestRegionForecastStaleAndEmpty(t *testing.T) {
	old := time.Now().Add(-time.Hour)
	for _, tt := range []struct {
		name string
		fc   forecast.RegionForecast
		want string
	}{
		{"belum pernah diambil", forecast.RegionForecast{}, forecast.StatusEmpty},
		{"pengambilan terakhir gagal", forecast.RegionForecast{FetchedAt: &old, LastFailed: true}, forecast.StatusStale},
	} {
		t.Run(tt.name, func(t *testing.T) {
			router := NewRouter(config.Config{Env: "test"}, Deps{Forecasts: &fakeForecasts{fc: tt.fc}})
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/regions/1/forecast", nil))

			var body struct {
				Status string           `json:"status"`
				Slots  []map[string]any `json:"slots"`
			}
			if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			if rec.Code != http.StatusOK || body.Status != tt.want {
				t.Errorf("status HTTP %d, status %q, ingin %q", rec.Code, body.Status, tt.want)
			}
			if body.Slots == nil {
				t.Error("slots harus array kosong, bukan null")
			}
		})
	}
}

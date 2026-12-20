package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"taktertinggal/server/internal/alert"
	"taktertinggal/server/internal/bmkg"
	"taktertinggal/server/internal/config"
	"taktertinggal/server/internal/forecast"
)

type fakeAlerts struct {
	fc     forecast.RegionForecast
	p      alert.Profile
	manual *alert.Manual
	err    error
	gotID  int64
}

func (f *fakeAlerts) RegionAlert(_ context.Context, id int64, now time.Time) (alert.RegionAlert, error) {
	f.gotID = id
	if f.err != nil {
		return alert.RegionAlert{}, f.err
	}
	return alert.Assess(f.fc, f.p, f.manual, now), nil
}

func TestRegionAlertOK(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	fetched := now.Add(-time.Hour)
	first := now.Add(-time.Hour)
	slots := make([]bmkg.Slot, 8)
	for i := range slots {
		slots[i] = bmkg.Slot{Time: first.Add(time.Duration(i) * forecast.SlotDuration), WeatherCode: 63, WeatherDesc: "Hujan Sedang"}
	}
	slots[2].WeatherCode, slots[2].WeatherDesc = 95, "Hujan Petir"

	fake := &fakeAlerts{
		fc: forecast.RegionForecast{
			Region:    forecast.Region{ID: 7, Kind: "rt", Name: "RT 001"},
			Kelurahan: forecast.Region{ID: 1, Kind: "kelurahan", Name: "Kampung Melayu", Adm4: "31.75.03.1001"},
			FetchedAt: &fetched, LastAttemptAt: &fetched,
			Slots: slots,
		},
		p: alert.Profile{ID: 7, Kind: "rt", Name: "RT 001", Risk: alert.RiskHigh},
		manual: &alert.Manual{RegionID: 1, Level: alert.Awas, Source: "simulation",
			Reason: "Mode simulasi juri", EffectiveAt: now.Add(-10 * time.Minute)},
	}
	router := NewRouter(config.Config{Env: "test"}, Deps{Alerts: fake})
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/regions/7/alert", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status HTTP = %d, body %s", rec.Code, rec.Body)
	}
	if fake.gotID != 7 {
		t.Errorf("id = %d, ingin 7", fake.gotID)
	}

	var body struct {
		Region        map[string]any `json:"region"`
		RiskLevel     string         `json:"risk_level"`
		Level         string         `json:"level"`
		LevelLabel    string         `json:"level_label"`
		ComputedLevel string         `json:"computed_level"`
		Manual        *struct {
			Level     string `json:"level"`
			Source    string `json:"source"`
			ExpiresAt string `json:"expires_at"`
		} `json:"manual"`
		Reasons []reasonJSON `json:"reasons"`
		Tasks   []taskJSON   `json:"tasks"`
		Next24h struct {
			Rainfall  float64  `json:"rainfall_mm"`
			Estimated bool     `json:"rain_estimated"`
			Thunder   bool     `json:"thunderstorm"`
			Prev      *float64 `json:"previous_rainfall_mm"`
			Level     string   `json:"level"`
			Computed  string   `json:"computed_level"`
			Matrix    string   `json:"matrix_level"`
		} `json:"next_24h"`
		Days []struct {
			Date    string       `json:"date"`
			Level   string       `json:"level"`
			Reasons []reasonJSON `json:"reasons"`
		} `json:"days"`
		ForecastStatus string `json:"forecast_status"`
		Source         string `json:"source"`
		Disclaimer     string `json:"disclaimer"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}

	// 7 slot sedang x 5 mm + 1 slot petir 10 mm = 45 mm di rawan tinggi:
	// Waspada. Simulasi menaikkan ke Awas.
	if body.Next24h.Rainfall != 45 || !body.Next24h.Estimated || !body.Next24h.Thunder || body.Next24h.Prev != nil {
		t.Errorf("next_24h = %+v", body.Next24h)
	}
	if body.ComputedLevel != "waspada" || body.Level != "awas" || body.LevelLabel != "Awas" ||
		body.Next24h.Matrix != "waspada" || body.Next24h.Level != "awas" {
		t.Errorf("level = %s/%s, next_24h = %+v", body.Level, body.ComputedLevel, body.Next24h)
	}
	if body.Manual == nil || body.Manual.Source != "simulation" || body.Manual.ExpiresAt == "" {
		t.Errorf("manual = %+v", body.Manual)
	}
	codes := ""
	for _, r := range body.Reasons {
		codes += r.Code + ","
	}
	if codes != "rainfall_matrix,thunderstorm,manual_raise," {
		t.Errorf("alasan = %s", codes)
	}
	if len(body.Tasks) == 0 || body.Tasks[0].Key != "awas_cut_power" {
		t.Errorf("tugas = %+v", body.Tasks)
	}
	if len(body.Days) == 0 || body.Days[0].Reasons == nil {
		t.Errorf("days = %+v", body.Days)
	}
	if body.RiskLevel != "high" || body.Region["kind"] != "rt" || body.ForecastStatus != forecast.StatusFresh ||
		body.Source != "BMKG" || body.Disclaimer == "" {
		t.Errorf("metadata = %+v", body)
	}
}

func TestRegionAlertErrors(t *testing.T) {
	tests := []struct {
		name     string
		path     string
		reader   AlertReader
		wantCode int
		wantErr  string
	}{
		{"tanpa database", "/api/regions/1/alert", nil, http.StatusServiceUnavailable, "database_disabled"},
		{"id bukan angka", "/api/regions/x/alert", &fakeAlerts{}, http.StatusBadRequest, "invalid_region_id"},
		{"id negatif", "/api/regions/-3/alert", &fakeAlerts{}, http.StatusBadRequest, "invalid_region_id"},
		{"tidak ada", "/api/regions/99/alert", &fakeAlerts{err: alert.ErrRegionNotFound}, http.StatusNotFound, "region_not_found"},
		{"galat database", "/api/regions/1/alert", &fakeAlerts{err: errors.New("putus")}, http.StatusInternalServerError, "internal_error"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			router := NewRouter(config.Config{Env: "test"}, Deps{Alerts: tt.reader})
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tt.path, nil))
			if rec.Code != tt.wantCode {
				t.Fatalf("status HTTP = %d, ingin %d", rec.Code, tt.wantCode)
			}
			var body errorBody
			if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			if body.Error != tt.wantErr {
				t.Errorf("galat = %+v, ingin %q", body, tt.wantErr)
			}
		})
	}
}

func TestRegionAlertEmptyLists(t *testing.T) {
	router := NewRouter(config.Config{Env: "test"}, Deps{Alerts: &fakeAlerts{p: alert.Profile{Risk: alert.RiskLow}}})
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/regions/1/alert", nil))
	var body map[string]any
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if body["level"] != "normal" || body["forecast_status"] != forecast.StatusEmpty {
		t.Errorf("tanpa data: %v", body)
	}
	if days, ok := body["days"].([]any); !ok || len(days) != 0 {
		t.Errorf("days harus array kosong, dapat %v", body["days"])
	}
	if body["manual"] != nil {
		t.Errorf("manual harus null, dapat %v", body["manual"])
	}
}

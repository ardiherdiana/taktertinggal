package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"taktertinggal/server/internal/alert"
)

// AlertReader dipenuhi oleh *alert.Store.
type AlertReader interface {
	RegionAlert(ctx context.Context, regionID int64, now time.Time) (alert.RegionAlert, error)
}

// Disclaimer wajib tampil bersama level: ambang matriks rancangan tim.
const Disclaimer = "Level ini hasil aturan TakTertinggal dari prakiraan BMKG, bukan peringatan resmi. Ikuti arahan resmi BMKG dan BPBD."

type reasonJSON struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type taskJSON struct {
	Key  string `json:"key"`
	Text string `json:"text"`
}

type manualJSON struct {
	RegionID    int64  `json:"region_id"`
	Level       string `json:"level"`
	Source      string `json:"source"`
	Reason      string `json:"reason"`
	EffectiveAt string `json:"effective_at"`
	ExpiresAt   string `json:"expires_at"`
}

type alertWindowJSON struct {
	rainJSON
	// PreviousRainfallMM adalah hujan 24 jam sebelum jendela (aturan dua
	// hari lebat di zona longsor). Null bila tidak ada datanya.
	PreviousRainfallMM *float64 `json:"previous_rainfall_mm"`
	Level              string   `json:"level"`
	ComputedLevel      string   `json:"computed_level"`
	MatrixLevel        string   `json:"matrix_level"`
}

type alertDayJSON struct {
	Date string `json:"date"`
	alertWindowJSON
	Reasons []reasonJSON `json:"reasons"`
}

type alertJSON struct {
	Region        regionJSON      `json:"region"`
	Kelurahan     regionJSON      `json:"kelurahan"`
	RiskLevel     string          `json:"risk_level"`
	LandslideZone bool            `json:"landslide_zone"`
	Level         string          `json:"level"`
	LevelLabel    string          `json:"level_label"`
	ComputedLevel string          `json:"computed_level"`
	Manual        *manualJSON     `json:"manual"`
	Reasons       []reasonJSON    `json:"reasons"`
	Tasks         []taskJSON      `json:"tasks"`
	Next24h       alertWindowJSON `json:"next_24h"`
	Days          []alertDayJSON  `json:"days"`
	// ForecastStatus sama dengan status di endpoint prakiraan.
	ForecastStatus string  `json:"forecast_status"`
	FetchedAt      *string `json:"fetched_at"`
	Source         string  `json:"source"`
	Disclaimer     string  `json:"disclaimer"`
	EvaluatedAt    string  `json:"evaluated_at"`
}

// regionAlert melayani GET /api/regions/{id}/alert: level siaga wilayah,
// alasannya, tugas keluarga, dan perkiraan level per hari.
func regionAlert(reader AlertReader, now func() time.Time) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if reader == nil {
			writeError(w, http.StatusServiceUnavailable, "database_disabled", "server berjalan tanpa database")
			return
		}
		id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
		if err != nil || id <= 0 {
			writeError(w, http.StatusBadRequest, "invalid_region_id", "id wilayah harus bilangan bulat positif")
			return
		}

		t := now().UTC()
		a, err := reader.RegionAlert(r.Context(), id, t)
		if errors.Is(err, alert.ErrRegionNotFound) {
			writeError(w, http.StatusNotFound, "region_not_found", "wilayah tidak ditemukan")
			return
		}
		if err != nil {
			slog.ErrorContext(r.Context(), "gagal menghitung level siaga", "region_id", id, "err", err)
			writeError(w, http.StatusInternalServerError, "internal_error", "gagal menghitung level siaga")
			return
		}
		writeJSON(w, http.StatusOK, toAlertJSON(a, t))
	}
}

func toReasonsJSON(rs []alert.Reason) []reasonJSON {
	out := make([]reasonJSON, len(rs))
	for i, r := range rs {
		out[i] = reasonJSON{Code: r.Code, Message: r.Message}
	}
	return out
}

func toAlertWindowJSON(w alert.Window) alertWindowJSON {
	out := alertWindowJSON{
		rainJSON:      toRainJSON(w.Rain),
		Level:         w.Result.Level.String(),
		ComputedLevel: w.Result.Computed.String(),
		MatrixLevel:   w.Result.Matrix.String(),
	}
	if w.Prev != nil {
		mm := w.Prev.RainfallMM()
		out.PreviousRainfallMM = &mm
	}
	return out
}

func toAlertJSON(a alert.RegionAlert, now time.Time) alertJSON {
	res := a.Current.Result
	out := alertJSON{
		Region:         regionJSON(a.Forecast.Region),
		Kelurahan:      regionJSON(a.Forecast.Kelurahan),
		RiskLevel:      string(a.Profile.Risk),
		LandslideZone:  a.Profile.LandslideZone,
		Level:          res.Level.String(),
		LevelLabel:     res.Level.Label(),
		ComputedLevel:  res.Computed.String(),
		Reasons:        toReasonsJSON(res.Reasons),
		Tasks:          make([]taskJSON, 0, len(a.Tasks)),
		Next24h:        toAlertWindowJSON(a.Current),
		Days:           make([]alertDayJSON, 0, len(a.Days)),
		ForecastStatus: a.Forecast.Status(now),
		FetchedAt:      rfc3339(a.Forecast.FetchedAt),
		Source:         "BMKG",
		Disclaimer:     Disclaimer,
		EvaluatedAt:    a.EvaluatedAt.UTC().Format(time.RFC3339),
	}
	if m := a.Manual; m != nil {
		out.Manual = &manualJSON{
			RegionID:    m.RegionID,
			Level:       m.Level.String(),
			Source:      m.Source,
			Reason:      m.Reason,
			EffectiveAt: m.EffectiveAt.UTC().Format(time.RFC3339),
			ExpiresAt:   m.EffectiveAt.Add(alert.ManualValidity).UTC().Format(time.RFC3339),
		}
	}
	for _, t := range a.Tasks {
		out.Tasks = append(out.Tasks, taskJSON{Key: t.Key, Text: t.Text})
	}
	for _, d := range a.Days {
		out.Days = append(out.Days, alertDayJSON{
			Date:            d.Date,
			alertWindowJSON: toAlertWindowJSON(d.Window),
			Reasons:         toReasonsJSON(d.Result.Reasons),
		})
	}
	return out
}

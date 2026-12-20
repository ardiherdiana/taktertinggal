package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"taktertinggal/server/internal/bmkg"
	"taktertinggal/server/internal/forecast"
)

// ForecastReader dipenuhi oleh *forecast.Store.
type ForecastReader interface {
	RegionForecast(ctx context.Context, regionID int64, now time.Time) (forecast.RegionForecast, error)
}

type regionJSON struct {
	ID   int64  `json:"id"`
	Kind string `json:"kind"`
	Name string `json:"name"`
	Adm4 string `json:"adm4,omitempty"`
}

type slotJSON struct {
	Time       string   `json:"time"`
	RainfallMM *float64 `json:"rainfall_mm"`
	// RainfallEstimateMM terisi bila tp kosong: perkiraan dari kode cuaca.
	RainfallEstimateMM *float64 `json:"rainfall_estimate_mm"`
	WeatherCode        int      `json:"weather_code"`
	WeatherDesc        string   `json:"weather_desc"`
	WeatherDescEN      string   `json:"weather_desc_en,omitempty"`
	TemperatureC       *float64 `json:"temperature_c"`
	HumidityPct        *float64 `json:"humidity_pct"`
	WindSpeedKmh       *float64 `json:"wind_speed_kmh"`
	WindFrom           string   `json:"wind_from,omitempty"`
}

type rainJSON struct {
	From string `json:"from"`
	To   string `json:"to"`
	// RainfallMM dipakai mesin aturan: tp bila ada, ditambah perkiraan dari
	// kode cuaca untuk slot tanpa tp. RainEstimated menandai perkiraan itu.
	RainfallMM        float64 `json:"rainfall_mm"`
	RainEstimated     bool    `json:"rain_estimated"`
	EstimatedSlots    int     `json:"estimated_slots"`
	TotalRainfallMM   float64 `json:"total_rainfall_mm"`
	Slots             int     `json:"slots"`
	SlotsWithRainfall int     `json:"slots_with_rainfall"`
	RainySlots        int     `json:"rainy_slots"`
	Thunderstorm      bool    `json:"thunderstorm"`
	Complete          bool    `json:"complete"`
}

type forecastJSON struct {
	Region    regionJSON `json:"region"`
	Kelurahan regionJSON `json:"kelurahan"`
	// Source wajib ditampilkan client: data milik BMKG.
	Source string `json:"source"`
	// Status: fresh, stale (data terakhir, pengambilan terbaru gagal atau
	// sudah lama), atau empty (belum pernah berhasil diambil).
	Status        string     `json:"status"`
	FetchedAt     *string    `json:"fetched_at"`
	LastAttemptAt *string    `json:"last_attempt_at"`
	AnalysisAt    *string    `json:"analysis_at"`
	Next24h       rainJSON   `json:"next_24h"`
	Slots         []slotJSON `json:"slots"`
}

// regionForecast melayani GET /api/regions/{id}/forecast: prakiraan BMKG
// dari cache untuk sebuah wilayah. RW dan RT memakai prakiraan kelurahan
// induknya.
func regionForecast(reader ForecastReader, now func() time.Time) http.HandlerFunc {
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
		fc, err := reader.RegionForecast(r.Context(), id, t)
		if errors.Is(err, forecast.ErrRegionNotFound) {
			writeError(w, http.StatusNotFound, "region_not_found", "wilayah tidak ditemukan")
			return
		}
		if err != nil {
			slog.ErrorContext(r.Context(), "gagal membaca prakiraan", "region_id", id, "err", err)
			writeError(w, http.StatusInternalServerError, "internal_error", "gagal membaca prakiraan")
			return
		}

		writeJSON(w, http.StatusOK, toForecastJSON(fc, t))
	}
}

func toForecastJSON(fc forecast.RegionForecast, now time.Time) forecastJSON {
	out := forecastJSON{
		Region:        regionJSON(fc.Region),
		Kelurahan:     regionJSON(fc.Kelurahan),
		Source:        "BMKG",
		Status:        fc.Status(now),
		FetchedAt:     rfc3339(fc.FetchedAt),
		LastAttemptAt: rfc3339(fc.LastAttemptAt),
		AnalysisAt:    rfc3339(fc.AnalysisAt),
		Slots:         make([]slotJSON, 0, len(fc.Slots)),
	}

	// Jendela 24 jam dimulai dari slot yang sedang berjalan.
	from := now
	if len(fc.Slots) > 0 {
		from = fc.Slots[0].Time
	}
	out.Next24h = toRainJSON(forecast.SummarizeRain(fc.Slots, from))

	for _, s := range fc.Slots {
		out.Slots = append(out.Slots, toSlotJSON(s))
	}
	return out
}

func toRainJSON(rain forecast.RainSummary) rainJSON {
	return rainJSON{
		From:              rain.From.Format(time.RFC3339),
		To:                rain.To.Format(time.RFC3339),
		RainfallMM:        rain.RainfallMM(),
		RainEstimated:     rain.Estimated(),
		EstimatedSlots:    rain.SlotsEstimated,
		TotalRainfallMM:   rain.TotalMM,
		Slots:             rain.Slots,
		SlotsWithRainfall: rain.SlotsWithRainfall,
		RainySlots:        rain.RainySlots,
		Thunderstorm:      rain.Thunderstorm,
		Complete:          rain.Complete(),
	}
}

func toSlotJSON(s bmkg.Slot) slotJSON {
	var estimate *float64
	if s.RainfallMM == nil {
		v := forecast.EstimateMM(s)
		estimate = &v
	}
	return slotJSON{
		Time:               s.Time.UTC().Format(time.RFC3339),
		RainfallMM:         s.RainfallMM,
		RainfallEstimateMM: estimate,
		WeatherCode:        s.WeatherCode,
		WeatherDesc:        s.WeatherDesc,
		WeatherDescEN:      s.WeatherDescEN,
		TemperatureC:       s.TemperatureC,
		HumidityPct:        s.HumidityPct,
		WindSpeedKmh:       s.WindSpeedKmh,
		WindFrom:           s.WindFrom,
	}
}

func rfc3339(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := t.UTC().Format(time.RFC3339)
	return &s
}

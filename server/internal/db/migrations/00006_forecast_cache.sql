-- Cache prakiraan BMKG per slot 3 jam dan status pengambilan per kelurahan.

-- +goose Up
-- Satu baris per kelurahan per waktu prakiraan (UTC). Pengambilan baru
-- menimpa slot yang sama (upsert), jadi tidak ada duplikat. Slot lampau
-- disimpan beberapa hari untuk riwayat, lalu dipangkas oleh penjadwal.
CREATE TABLE forecast_slots (
    region_id       bigint NOT NULL REFERENCES regions (id) ON DELETE CASCADE,
    valid_at        timestamptz NOT NULL,
    -- Field tp BMKG (mm per slot). NULL bila BMKG tidak mengirimnya.
    rainfall_mm     numeric(6, 1) CHECK (rainfall_mm >= 0),
    weather_code    smallint NOT NULL CHECK (weather_code >= 0),
    weather_desc    text NOT NULL CHECK (length(weather_desc) <= 100),
    weather_desc_en text CHECK (length(weather_desc_en) <= 100),
    temperature_c   numeric(4, 1),
    humidity_pct    numeric(4, 1) CHECK (humidity_pct BETWEEN 0 AND 100),
    wind_speed_kmh  numeric(5, 1) CHECK (wind_speed_kmh >= 0),
    wind_from       text CHECK (length(wind_from) <= 10),
    -- Waktu analisis model BMKG yang menghasilkan slot ini.
    analysis_at     timestamptz,
    -- Arsip respons mentah tempat slot ini berasal.
    forecast_id     bigint REFERENCES bmkg_forecasts (id) ON DELETE SET NULL,
    fetched_at      timestamptz NOT NULL,

    PRIMARY KEY (region_id, valid_at)
);

CREATE INDEX forecast_slots_forecast_idx ON forecast_slots (forecast_id);

-- Status pengambilan per kelurahan. last_success_at tetap menyimpan waktu
-- sukses terakhir walau pengambilan berikutnya gagal, supaya aplikasi bisa
-- menampilkan "data terakhir beserta waktunya".
CREATE TABLE forecast_fetch_status (
    region_id            bigint PRIMARY KEY REFERENCES regions (id) ON DELETE CASCADE,
    last_attempt_at      timestamptz NOT NULL,
    last_success_at      timestamptz,
    last_error           text CHECK (length(last_error) <= 500),
    consecutive_failures integer NOT NULL DEFAULT 0 CHECK (consecutive_failures >= 0),
    last_forecast_id     bigint REFERENCES bmkg_forecasts (id) ON DELETE SET NULL,

    CHECK (last_success_at IS NULL OR last_success_at <= last_attempt_at),
    CHECK ((last_error IS NULL) = (consecutive_failures = 0))
);

CREATE INDEX forecast_fetch_status_forecast_idx ON forecast_fetch_status (last_forecast_id);

-- +goose Down
DROP TABLE forecast_fetch_status;
DROP TABLE forecast_slots;

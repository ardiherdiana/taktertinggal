-- Cache prakiraan BMKG, riwayat level siaga, dan tas siaga per rumah tangga.

-- +goose Up
-- Respons mentah API prakiraan BMKG per kelurahan (adm4). Satu baris per
-- pengambilan, supaya data terakhir tetap bisa ditampilkan saat API gagal.
CREATE TABLE bmkg_forecasts (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    adm4       text NOT NULL CHECK (adm4 ~ '^[0-9]{2}\.[0-9]{2}\.[0-9]{2}\.[0-9]{4}$'),
    fetched_at timestamptz NOT NULL DEFAULT now(),
    raw        jsonb NOT NULL
);

CREATE INDEX bmkg_forecasts_adm4_fetched_idx ON bmkg_forecasts (adm4, fetched_at DESC);

-- Riwayat level siaga per wilayah. Level berlaku = baris terbaru.
-- source 'computed' berasal dari matriks hujan x rawan, 'manual' dari RT/BPBD,
-- 'simulation' dari mode simulasi untuk juri.
CREATE TABLE alert_levels (
    id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    region_id       bigint NOT NULL REFERENCES regions (id) ON DELETE CASCADE,
    level           text NOT NULL CHECK (level IN ('normal', 'waspada', 'siaga', 'awas')),
    -- Hasil hitungan saat level ini ditetapkan.
    computed_level  text NOT NULL CHECK (computed_level IN ('normal', 'waspada', 'siaga', 'awas')),
    source          text NOT NULL CHECK (source IN ('computed', 'manual', 'simulation')),
    rainfall_24h_mm numeric(6, 1) CHECK (rainfall_24h_mm >= 0),
    forecast_id     bigint REFERENCES bmkg_forecasts (id) ON DELETE SET NULL,
    set_by          bigint REFERENCES users (id) ON DELETE SET NULL,
    reason          text CHECK (length(reason) <= 500),
    effective_at    timestamptz NOT NULL DEFAULT now(),
    created_at      timestamptz NOT NULL DEFAULT now(),

    CONSTRAINT alert_levels_computed_matches CHECK (source <> 'computed' OR level = computed_level),
    -- Level manual boleh menaikkan, tidak boleh di bawah hasil hitungan.
    CONSTRAINT alert_levels_not_below_computed CHECK (alert_level_rank(level) >= alert_level_rank(computed_level)),
    CONSTRAINT alert_levels_manual_has_reason CHECK (source = 'computed' OR (reason IS NOT NULL AND length(btrim(reason)) > 0))
);

CREATE INDEX alert_levels_region_effective_idx ON alert_levels (region_id, effective_at DESC);

-- Checklist tas siaga. Daftar bawaannya ditentukan aplikasi, item_key stabil
-- supaya status centang tetap cocok walau label diganti.
CREATE TABLE go_bag_items (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    household_id bigint NOT NULL REFERENCES households (id) ON DELETE CASCADE,
    item_key     text NOT NULL CHECK (item_key ~ '^[a-z0-9_]{1,40}$'),
    label        text NOT NULL CHECK (length(btrim(label)) BETWEEN 1 AND 100),
    sort_order   smallint NOT NULL DEFAULT 0,
    is_checked   boolean NOT NULL DEFAULT false,
    checked_by   bigint REFERENCES users (id) ON DELETE SET NULL,
    checked_at   timestamptz,
    updated_at   timestamptz NOT NULL DEFAULT now(),

    UNIQUE (household_id, item_key),
    CHECK (is_checked OR (checked_by IS NULL AND checked_at IS NULL)),
    CHECK (NOT is_checked OR checked_at IS NOT NULL)
);

CREATE TRIGGER go_bag_items_set_updated_at
    BEFORE UPDATE ON go_bag_items
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- +goose Down
DROP TABLE go_bag_items;
DROP TABLE alert_levels;
DROP TABLE bmkg_forecasts;

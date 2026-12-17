-- Fondasi: PostGIS dan fungsi bersama.

-- +goose Up
-- Butuh hak superuser, atau ekstensi sudah dipasang lebih dulu oleh admin
-- database (image postgis/postgis sudah memasangnya di POSTGRES_DB).
CREATE EXTENSION IF NOT EXISTS postgis;

-- Isi updated_at otomatis setiap kali baris diubah.
-- +goose StatementBegin
CREATE FUNCTION set_updated_at() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    NEW.updated_at = now();
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

-- Urutan level siaga, dipakai CHECK untuk membandingkan dua level.
CREATE FUNCTION alert_level_rank(level text) RETURNS int
LANGUAGE sql IMMUTABLE STRICT PARALLEL SAFE
RETURN array_position(ARRAY['normal', 'waspada', 'siaga', 'awas'], level);

-- +goose Down
DROP FUNCTION alert_level_rank(text);
DROP FUNCTION set_updated_at();
-- Ekstensi postgis sengaja tidak dihapus: bisa jadi dipasang oleh admin
-- database atau dipakai ekstensi lain (postgis_topology di image resmi).

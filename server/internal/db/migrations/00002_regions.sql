-- Wilayah bertingkat (kelurahan, RW, RT) dan titik kumpul.

-- +goose Up
CREATE TABLE regions (
    id             bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    kind           text NOT NULL CHECK (kind IN ('kelurahan', 'rw', 'rt')),
    parent_id      bigint,
    parent_kind    text,
    -- Kode unik, misalnya 31.75.03.1001, 31.75.03.1001.RW01, 31.75.03.1001.RW01.RT001.
    code           text NOT NULL UNIQUE CHECK (code ~ '^[0-9]{2}\.[0-9]{2}\.[0-9]{2}\.[0-9]{4}(\.RW[0-9]{2}(\.RT[0-9]{3})?)?$'),
    name           text NOT NULL CHECK (length(btrim(name)) BETWEEN 1 AND 100),
    -- Kode wilayah BMKG (adm4), hanya untuk kelurahan.
    adm4           text UNIQUE CHECK (adm4 ~ '^[0-9]{2}\.[0-9]{2}\.[0-9]{2}\.[0-9]{4}$'),
    risk_level     text NOT NULL DEFAULT 'low' CHECK (risk_level IN ('low', 'medium', 'high')),
    landslide_zone boolean NOT NULL DEFAULT false,
    area           geometry(MultiPolygon, 4326),
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now(),

    -- Pasangan (id, kind) jadi target FK supaya induk dan tingkatnya bisa dicek.
    UNIQUE (id, kind),
    FOREIGN KEY (parent_id, parent_kind) REFERENCES regions (id, kind) ON DELETE RESTRICT,
    -- Kelurahan tanpa induk, RW di bawah kelurahan, RT di bawah RW.
    CONSTRAINT regions_hierarchy CHECK (
        (kind = 'kelurahan' AND parent_id IS NULL AND parent_kind IS NULL)
        OR (kind = 'rw' AND parent_id IS NOT NULL AND parent_kind = 'kelurahan')
        OR (kind = 'rt' AND parent_id IS NOT NULL AND parent_kind = 'rw')
    ),
    CONSTRAINT regions_adm4_kelurahan CHECK ((kind = 'kelurahan') = (adm4 IS NOT NULL))
);

CREATE INDEX regions_parent_idx ON regions (parent_id);
CREATE INDEX regions_area_gist ON regions USING gist (area);

CREATE TRIGGER regions_set_updated_at
    BEFORE UPDATE ON regions
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE assembly_points (
    id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    region_id     bigint NOT NULL REFERENCES regions (id) ON DELETE RESTRICT,
    name          text NOT NULL CHECK (length(btrim(name)) BETWEEN 1 AND 120),
    facility_type text NOT NULL DEFAULT 'other'
                  CHECK (facility_type IN ('government_office', 'school', 'place_of_worship', 'health', 'field', 'other')),
    address       text CHECK (length(address) <= 200),
    location      geometry(Point, 4326) NOT NULL,
    capacity      integer CHECK (capacity > 0),
    notes         text CHECK (length(notes) <= 500),
    is_active     boolean NOT NULL DEFAULT true,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX assembly_points_region_idx ON assembly_points (region_id);
CREATE INDEX assembly_points_location_gist ON assembly_points USING gist (location);

CREATE TRIGGER assembly_points_set_updated_at
    BEFORE UPDATE ON assembly_points
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- +goose Down
DROP TABLE assembly_points;
DROP TABLE regions;

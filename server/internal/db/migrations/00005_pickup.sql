-- Status keselamatan dan permintaan jemput, serta log akses identitas warga rentan.

-- +goose Up
-- Satu baris per laporan. 'safe' adalah laporan "saya aman". Permintaan jemput
-- berjalan need_help -> being_picked_up -> picked_up (atau cancelled) dengan
-- mengubah baris yang sama, supaya klaim relawan bisa dibuat atomik:
--   UPDATE ... SET status = 'being_picked_up' WHERE id = $1 AND status = 'need_help'
CREATE TABLE safety_reports (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    resident_id  bigint NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    status       text NOT NULL CHECK (status IN ('safe', 'need_help', 'being_picked_up', 'picked_up', 'cancelled')),
    -- Warga sendiri, keluarga, atau RT.
    reported_by  bigint REFERENCES users (id) ON DELETE SET NULL,
    volunteer_id bigint REFERENCES users (id),
    note         text CHECK (length(note) <= 300),
    location     geometry(Point, 4326),
    created_at   timestamptz NOT NULL DEFAULT now(),
    claimed_at   timestamptz,
    resolved_at  timestamptz,
    updated_at   timestamptz NOT NULL DEFAULT now(),

    CONSTRAINT safety_reports_status_fields CHECK (
        (status IN ('safe', 'need_help')
            AND volunteer_id IS NULL AND claimed_at IS NULL AND resolved_at IS NULL)
        OR (status = 'being_picked_up'
            AND volunteer_id IS NOT NULL AND claimed_at IS NOT NULL AND resolved_at IS NULL)
        OR (status = 'picked_up'
            AND volunteer_id IS NOT NULL AND claimed_at IS NOT NULL AND resolved_at IS NOT NULL)
        OR (status = 'cancelled' AND resolved_at IS NOT NULL)
    ),
    CHECK (volunteer_id IS NULL OR volunteer_id <> resident_id),
    CHECK (claimed_at IS NULL OR claimed_at >= created_at),
    CHECK (resolved_at IS NULL OR resolved_at >= created_at)
);

-- Paling banyak satu permintaan jemput yang masih terbuka per warga.
CREATE UNIQUE INDEX safety_reports_one_open_idx ON safety_reports (resident_id)
    WHERE status IN ('need_help', 'being_picked_up');
CREATE INDEX safety_reports_resident_created_idx ON safety_reports (resident_id, created_at DESC);
CREATE INDEX safety_reports_volunteer_idx ON safety_reports (volunteer_id) WHERE volunteer_id IS NOT NULL;
CREATE INDEX safety_reports_location_gist ON safety_reports USING gist (location);

CREATE TRIGGER safety_reports_set_updated_at
    BEFORE UPDATE ON safety_reports
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- Setiap kali identitas warga rentan dibuka (daftar jemput atau detail),
-- server menulis satu baris di sini. Log hanya bisa ditambah.
CREATE TABLE vulnerable_access_logs (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    viewer_id   bigint NOT NULL REFERENCES users (id),
    viewer_role text NOT NULL CHECK (viewer_role IN ('resident', 'family', 'volunteer', 'rt_head', 'admin')),
    resident_id bigint NOT NULL REFERENCES users (id),
    region_id   bigint REFERENCES regions (id),
    action      text NOT NULL CHECK (action IN ('list', 'detail')),
    -- Level siaga yang berlaku saat akses terjadi.
    alert_level text NOT NULL CHECK (alert_level IN ('normal', 'waspada', 'siaga', 'awas')),
    accessed_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX vulnerable_access_logs_resident_idx ON vulnerable_access_logs (resident_id, accessed_at DESC);
CREATE INDEX vulnerable_access_logs_viewer_idx ON vulnerable_access_logs (viewer_id, accessed_at DESC);

-- +goose StatementBegin
CREATE FUNCTION forbid_log_change() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'log akses % tidak boleh diubah atau dihapus', TG_TABLE_NAME
        USING ERRCODE = 'insufficient_privilege';
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER vulnerable_access_logs_append_only
    BEFORE UPDATE OR DELETE ON vulnerable_access_logs
    FOR EACH ROW EXECUTE FUNCTION forbid_log_change();

-- +goose Down
DROP TABLE vulnerable_access_logs;
DROP FUNCTION forbid_log_change();
DROP TABLE safety_reports;

-- Rumah tangga, pengguna dan perannya, relasi keluarga, dan profil warga rentan.

-- +goose Up
CREATE TABLE households (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    rt_id      bigint NOT NULL,
    rt_kind    text NOT NULL DEFAULT 'rt' CHECK (rt_kind = 'rt'),
    name       text NOT NULL CHECK (length(btrim(name)) BETWEEN 1 AND 100),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),

    UNIQUE (id, rt_id),
    FOREIGN KEY (rt_id, rt_kind) REFERENCES regions (id, kind) ON DELETE RESTRICT
);

CREATE INDEX households_rt_idx ON households (rt_id);

CREATE TRIGGER households_set_updated_at
    BEFORE UPDATE ON households
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE users (
    id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    -- Nomor HP dalam format E.164 (+62...), dinormalkan oleh server sebelum disimpan.
    phone         text NOT NULL UNIQUE CHECK (phone ~ '^\+62[0-9]{8,13}$'),
    password_hash text NOT NULL CHECK (length(password_hash) >= 50),
    full_name     text NOT NULL CHECK (length(btrim(full_name)) BETWEEN 1 AND 100),
    role          text NOT NULL CHECK (role IN ('resident', 'family', 'volunteer', 'rt_head', 'admin')),
    rt_id         bigint,
    rt_kind       text NOT NULL DEFAULT 'rt' CHECK (rt_kind = 'rt'),
    household_id  bigint,
    is_active     boolean NOT NULL DEFAULT true,
    last_login_at timestamptz,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),

    FOREIGN KEY (rt_id, rt_kind) REFERENCES regions (id, kind) ON DELETE RESTRICT,
    -- Rumah tangga harus berada di RT yang sama dengan penggunanya.
    FOREIGN KEY (household_id, rt_id) REFERENCES households (id, rt_id) ON DELETE SET NULL (household_id),
    CONSTRAINT users_household_needs_rt CHECK (household_id IS NULL OR rt_id IS NOT NULL),
    -- Warga, relawan, dan ketua RT terikat pada satu RT. Admin dan keluarga
    -- (yang bisa tinggal di luar kelurahan) tidak wajib.
    CONSTRAINT users_role_needs_rt CHECK (role IN ('admin', 'family') OR rt_id IS NOT NULL)
);

CREATE INDEX users_rt_role_idx ON users (rt_id, role);
CREATE INDEX users_household_idx ON users (household_id);

CREATE TRIGGER users_set_updated_at
    BEFORE UPDATE ON users
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- Anggota keluarga (watcher) memantau status seorang warga. Baru berlaku
-- setelah warga itu menyetujuinya (approved_at terisi).
CREATE TABLE family_links (
    watcher_id   bigint NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    resident_id  bigint NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    relationship text NOT NULL CHECK (length(btrim(relationship)) BETWEEN 1 AND 50),
    approved_at  timestamptz,
    created_at   timestamptz NOT NULL DEFAULT now(),

    PRIMARY KEY (watcher_id, resident_id),
    CHECK (watcher_id <> resident_id),
    CHECK (approved_at IS NULL OR approved_at >= created_at)
);

CREATE INDEX family_links_resident_idx ON family_links (resident_id);

-- Profil warga rentan: hanya data yang dibutuhkan untuk skor jemput, dan
-- hanya dengan persetujuan yang tercatat. Menarik persetujuan berarti profil
-- dihapus.
CREATE TABLE vulnerable_profiles (
    user_id             bigint PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    category            text NOT NULL
                        CHECK (category IN ('elderly', 'disability', 'chronic_illness', 'pregnant', 'infant_care', 'other')),
    can_walk_alone      boolean NOT NULL,
    lives_alone         boolean NOT NULL,
    single_storey_house boolean NOT NULL,
    pregnant_or_infant  boolean NOT NULL DEFAULT false,
    -- Petunjuk singkat untuk penjemput, misalnya "butuh kursi roda".
    assistance_note     text CHECK (length(assistance_note) <= 200),
    -- Patokan rumah, bukan alamat lengkap.
    landmark            text CHECK (length(landmark) <= 200),
    home_location       geometry(Point, 4326),
    consent_version     text NOT NULL CHECK (length(btrim(consent_version)) BETWEEN 1 AND 50),
    consent_given_at    timestamptz NOT NULL,
    -- Warga sendiri, atau keluarga/RT atas nama warga.
    consent_given_by    bigint NOT NULL REFERENCES users (id),
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX vulnerable_profiles_home_gist ON vulnerable_profiles USING gist (home_location);

CREATE TRIGGER vulnerable_profiles_set_updated_at
    BEFORE UPDATE ON vulnerable_profiles
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- +goose Down
DROP TABLE vulnerable_profiles;
DROP TABLE family_links;
DROP TABLE users;
DROP TABLE households;

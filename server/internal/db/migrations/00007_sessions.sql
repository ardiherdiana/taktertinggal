-- Sesi masuk: token acak yang dibawa client di header Authorization.

-- +goose Up
-- Server hanya menyimpan hash SHA-256 token, bukan token aslinya, supaya
-- isi tabel yang bocor tidak bisa dipakai untuk masuk. Sesi dihapus saat
-- keluar, dan kedaluwarsa bila lama tidak dipakai atau sudah terlalu tua.
CREATE TABLE sessions (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id      bigint NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    token_hash   bytea NOT NULL UNIQUE CHECK (length(token_hash) = 32),
    created_at   timestamptz NOT NULL DEFAULT now(),
    last_used_at timestamptz NOT NULL DEFAULT now(),
    expires_at   timestamptz NOT NULL,

    CHECK (expires_at > created_at),
    CHECK (last_used_at >= created_at)
);

CREATE INDEX sessions_user_idx ON sessions (user_id);
CREATE INDEX sessions_expires_idx ON sessions (expires_at);

-- +goose Down
DROP TABLE sessions;

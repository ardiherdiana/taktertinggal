package auth

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// store berisi query akun dan sesi.
type store struct {
	pool *pgxpool.Pool
}

const userColumns = `u.id, u.phone, u.full_name, u.role, u.rt_id, u.household_id, u.is_active`

func scanUser(row pgx.Row, extra ...any) (User, error) {
	var u User
	dest := append([]any{&u.ID, &u.Phone, &u.FullName, &u.Role, &u.RTID, &u.HouseholdID, &u.IsActive}, extra...)
	err := row.Scan(dest...)
	return u, err
}

type newUser struct {
	Phone, Hash, FullName, Role string
	RTID                        *int64
}

func (s *store) insertUser(ctx context.Context, n newUser) (User, error) {
	u, err := scanUser(s.pool.QueryRow(ctx, `
		INSERT INTO users AS u (phone, password_hash, full_name, role, rt_id)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING `+userColumns, n.Phone, n.Hash, n.FullName, n.Role, n.RTID))
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.ConstraintName {
		case "users_phone_key":
			return User{}, ErrPhoneTaken
		case "users_rt_id_rt_kind_fkey", "users_role_needs_rt":
			return User{}, ErrInvalidRT
		}
	}
	return u, err
}

// userByPhone mengembalikan pengguna beserta hash kata sandinya.
func (s *store) userByPhone(ctx context.Context, phone string) (User, string, error) {
	var hash string
	u, err := scanUser(s.pool.QueryRow(ctx, `
		SELECT `+userColumns+`, u.password_hash FROM users u WHERE u.phone = $1`, phone), &hash)
	return u, hash, err
}

func (s *store) createSession(ctx context.Context, userID int64, hash []byte, now, expires time.Time) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO sessions (user_id, token_hash, created_at, last_used_at, expires_at)
		VALUES ($1, $2, $3, $3, $4)`, userID, hash, now, expires)
	return err
}

// recordLogin mencatat waktu masuk dan menghapus sesi lama pengguna yang
// sudah kedaluwarsa.
func (s *store) recordLogin(ctx context.Context, userID int64, now time.Time) error {
	if _, err := s.pool.Exec(ctx, `UPDATE users SET last_login_at = $2 WHERE id = $1`, userID, now); err != nil {
		return err
	}
	_, err := s.pool.Exec(ctx, `DELETE FROM sessions WHERE user_id = $1 AND expires_at <= $2`, userID, now)
	return err
}

type sessionRow struct {
	ID         int64
	CreatedAt  time.Time
	LastUsedAt time.Time
}

// sessionUser mencari sesi yang belum kedaluwarsa pada waktu now.
func (s *store) sessionUser(ctx context.Context, hash []byte, now time.Time) (User, sessionRow, error) {
	var sr sessionRow
	u, err := scanUser(s.pool.QueryRow(ctx, `
		SELECT `+userColumns+`, s.id, s.created_at, s.last_used_at
		FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.token_hash = $1 AND s.expires_at > $2`, hash, now),
		&sr.ID, &sr.CreatedAt, &sr.LastUsedAt)
	return u, sr, err
}

func (s *store) touchSession(ctx context.Context, id int64, now, expires time.Time) error {
	_, err := s.pool.Exec(ctx, `UPDATE sessions SET last_used_at = $2, expires_at = $3 WHERE id = $1`, id, now, expires)
	return err
}

func (s *store) deleteSession(ctx context.Context, hash []byte) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM sessions WHERE token_hash = $1`, hash)
	return err
}

package db

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"taktertinggal/server/internal/dbtest"
)

var appTables = []string{
	"alert_levels", "assembly_points", "bmkg_forecasts", "family_links",
	"forecast_fetch_status", "forecast_slots",
	"go_bag_items", "households", "regions", "safety_reports", "sessions", "users",
	"vulnerable_access_logs", "vulnerable_profiles",
}

func publicTables(t *testing.T, pool *pgxpool.Pool) []string {
	t.Helper()
	rows, err := pool.Query(context.Background(), `
		SELECT table_name FROM information_schema.tables
		WHERE table_schema = 'public' AND table_type = 'BASE TABLE'
		  AND table_name NOT IN ('goose_db_version', 'spatial_ref_sys')
		ORDER BY table_name`)
	if err != nil {
		t.Fatal(err)
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return names
}

func TestMigrateUpDownUp(t *testing.T) {
	pool := dbtest.New(t)
	ctx := context.Background()

	p, err := Migrator(pool, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()

	if _, err := p.Up(ctx); err != nil {
		t.Fatalf("up pertama: %v", err)
	}
	if got := publicTables(t, pool); !slices.Equal(got, appTables) {
		t.Fatalf("tabel setelah up = %v, ingin %v", got, appTables)
	}

	var postgis string
	if err := pool.QueryRow(ctx, `SELECT extversion FROM pg_extension WHERE extname = 'postgis'`).Scan(&postgis); err != nil {
		t.Fatalf("ekstensi postgis tidak terpasang: %v", err)
	}
	t.Logf("PostGIS %s", postgis)

	if _, err := p.DownTo(ctx, 0); err != nil {
		t.Fatalf("down ke 0: %v", err)
	}
	if got := publicTables(t, pool); len(got) != 0 {
		t.Fatalf("masih ada tabel setelah down: %v", got)
	}

	if _, err := p.Up(ctx); err != nil {
		t.Fatalf("up kedua: %v", err)
	}
	if got := publicTables(t, pool); !slices.Equal(got, appTables) {
		t.Fatalf("tabel setelah up kedua = %v, ingin %v", got, appTables)
	}

	// Migrate (dipakai saat server start) aman dipanggil berulang.
	if err := Migrate(ctx, pool, nil); err != nil {
		t.Fatalf("Migrate saat skema sudah terbaru: %v", err)
	}
}

// TestConstraints memastikan aturan penting dijaga oleh database sendiri,
// bukan hanya oleh kode server.
func TestConstraints(t *testing.T) {
	pool := dbtest.New(t)
	ctx := context.Background()
	if err := Migrate(ctx, pool, nil); err != nil {
		t.Fatal(err)
	}

	mustExec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	// wantViolation memastikan sql gagal dengan kode galat dan constraint yang
	// dimaksud (constraint kosong berarti cukup kode galatnya).
	wantViolation := func(name, constraint, code, sql string, args ...any) {
		t.Helper()
		_, err := pool.Exec(ctx, sql, args...)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) {
			t.Errorf("%s: ingin galat database, dapat %v", name, err)
			return
		}
		if code != "" && pgErr.Code != code {
			t.Errorf("%s: kode galat = %s (%s), ingin %s", name, pgErr.Code, pgErr.Message, code)
		}
		if constraint != "" && pgErr.ConstraintName != constraint {
			t.Errorf("%s: constraint = %q (%s), ingin %q", name, pgErr.ConstraintName, pgErr.Message, constraint)
		}
	}

	mustExec(`INSERT INTO regions (kind, code, name, adm4, risk_level) VALUES ('kelurahan', '31.75.03.1001', 'Kampung Melayu', '31.75.03.1001', 'high')`)
	mustExec(`INSERT INTO regions (kind, code, name, parent_id, parent_kind) VALUES ('rw', '31.75.03.1001.RW01', 'RW 01', 1, 'kelurahan')`)
	mustExec(`INSERT INTO regions (kind, code, name, parent_id, parent_kind) VALUES ('rt', '31.75.03.1001.RW01.RT001', 'RT 001', 2, 'rw')`)

	const hash = "$2a$12$abcdefghijklmnopqrstuuMzv5Q8bW1QY0gq3hJpFvQ0b3Yb0rK4m"

	// Wilayah.
	wantViolation("RT langsung di bawah kelurahan", "regions_hierarchy", "23514",
		`INSERT INTO regions (kind, code, name, parent_id, parent_kind) VALUES ('rt', '31.75.03.1001.RW09.RT001', 'RT 001', 1, 'kelurahan')`)
	wantViolation("parent_kind palsu", "regions_parent_id_parent_kind_fkey", "23503",
		`INSERT INTO regions (kind, code, name, parent_id, parent_kind) VALUES ('rt', '31.75.03.1001.RW01.RT002', 'RT 002', 1, 'rw')`)
	wantViolation("RW tanpa induk", "regions_hierarchy", "23514",
		`INSERT INTO regions (kind, code, name) VALUES ('rw', '31.75.03.1001.RW02', 'RW 02')`)

	// Pengguna.
	mustExec(`INSERT INTO users (phone, password_hash, full_name, role, rt_id) VALUES ('+6280000000010', $1, 'Warga Uji', 'resident', 3)`, hash)
	mustExec(`INSERT INTO users (phone, password_hash, full_name, role, rt_id) VALUES ('+6280000000004', $1, 'Relawan Uji', 'volunteer', 3)`, hash)
	wantViolation("nomor HP ganda", "users_phone_key", "23505",
		`INSERT INTO users (phone, password_hash, full_name, role, rt_id) VALUES ('+6280000000010', $1, 'Ganda', 'resident', 3)`, hash)
	wantViolation("nomor HP tanpa +62", "users_phone_check", "23514",
		`INSERT INTO users (phone, password_hash, full_name, role, rt_id) VALUES ('080000000011', $1, 'Format Lokal', 'resident', 3)`, hash)
	wantViolation("warga tanpa RT", "users_role_needs_rt", "23514",
		`INSERT INTO users (phone, password_hash, full_name, role) VALUES ('+6280000000012', $1, 'Tanpa RT', 'resident')`, hash)
	wantViolation("RT menunjuk ke RW", "users_rt_id_rt_kind_fkey", "23503",
		`INSERT INTO users (phone, password_hash, full_name, role, rt_id) VALUES ('+6280000000013', $1, 'Salah RT', 'resident', 2)`, hash)
	wantViolation("peran tidak dikenal", "users_role_check", "23514",
		`INSERT INTO users (phone, password_hash, full_name, role, rt_id) VALUES ('+6280000000014', $1, 'Peran Aneh', 'superuser', 3)`, hash)

	// Level siaga: manual tidak boleh di bawah hasil hitungan.
	mustExec(`INSERT INTO alert_levels (region_id, level, computed_level, source) VALUES (1, 'waspada', 'waspada', 'computed')`)
	mustExec(`INSERT INTO alert_levels (region_id, level, computed_level, source, set_by, reason) VALUES (1, 'siaga', 'waspada', 'manual', 1, 'Air kali naik')`)
	wantViolation("level manual di bawah hitungan", "alert_levels_not_below_computed", "23514",
		`INSERT INTO alert_levels (region_id, level, computed_level, source, set_by, reason) VALUES (1, 'normal', 'waspada', 'manual', 1, 'Turunkan')`)
	wantViolation("level manual tanpa alasan", "alert_levels_manual_has_reason", "23514",
		`INSERT INTO alert_levels (region_id, level, computed_level, source, set_by) VALUES (1, 'awas', 'waspada', 'manual', 1)`)
	wantViolation("hitungan berbeda dari level", "alert_levels_computed_matches", "23514",
		`INSERT INTO alert_levels (region_id, level, computed_level, source) VALUES (1, 'awas', 'waspada', 'computed')`)

	// Jemput: satu permintaan terbuka per warga, klaim wajib ada relawan.
	mustExec(`INSERT INTO safety_reports (resident_id, status, reported_by) VALUES (1, 'need_help', 1)`)
	wantViolation("dua permintaan terbuka", "safety_reports_one_open_idx", "23505",
		`INSERT INTO safety_reports (resident_id, status, reported_by) VALUES (1, 'need_help', 1)`)
	wantViolation("dijemput tanpa relawan", "safety_reports_status_fields", "23514",
		`UPDATE safety_reports SET status = 'being_picked_up', claimed_at = now() WHERE id = 1`)
	tag, err := pool.Exec(ctx, `UPDATE safety_reports SET status = 'being_picked_up', volunteer_id = 2, claimed_at = now() WHERE id = 1 AND status = 'need_help'`)
	if err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("klaim relawan: rows=%d err=%v", tag.RowsAffected(), err)
	}
	// Klaim kedua oleh relawan lain tidak mengubah apa pun.
	tag, err = pool.Exec(ctx, `UPDATE safety_reports SET status = 'being_picked_up', volunteer_id = 1, claimed_at = now() WHERE id = 1 AND status = 'need_help'`)
	if err != nil || tag.RowsAffected() != 0 {
		t.Fatalf("klaim ganda: rows=%d err=%v, ingin 0 baris", tag.RowsAffected(), err)
	}
	mustExec(`UPDATE safety_reports SET status = 'picked_up', resolved_at = now() WHERE id = 1`)
	// Setelah selesai, warga boleh membuat permintaan baru.
	mustExec(`INSERT INTO safety_reports (resident_id, status, reported_by) VALUES (1, 'need_help', 1)`)

	// Profil rentan wajib punya persetujuan.
	wantViolation("profil tanpa persetujuan", "", "23502",
		`INSERT INTO vulnerable_profiles (user_id, category, can_walk_alone, lives_alone, single_storey_house, consent_version, consent_given_by) VALUES (1, 'elderly', false, true, true, 'v1', 1)`)

	// Log akses hanya bisa ditambah.
	mustExec(`INSERT INTO vulnerable_access_logs (viewer_id, viewer_role, resident_id, action, alert_level) VALUES (2, 'volunteer', 1, 'list', 'siaga')`)
	wantViolation("ubah log akses", "", "42501", `UPDATE vulnerable_access_logs SET alert_level = 'awas'`)
	wantViolation("hapus log akses", "", "42501", `DELETE FROM vulnerable_access_logs`)

	// Titik kumpul memakai geometri Point 4326.
	wantViolation("SRID titik kumpul salah", "", "22023",
		`INSERT INTO assembly_points (region_id, name, location) VALUES (1, 'Salah SRID', ST_SetSRID(ST_MakePoint(106.86, -6.21), 3857))`)
}

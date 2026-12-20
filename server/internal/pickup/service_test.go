package pickup

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"taktertinggal/server/internal/alert"
	"taktertinggal/server/internal/auth"
	"taktertinggal/server/internal/db"
	"taktertinggal/server/internal/dbtest"
)

// fixture berisi dua RT dan akun untuk setiap peran. Semua data rekaan.
type fixture struct {
	pool     *pgxpool.Pool
	svc      *Service
	clock    *time.Time
	levels   map[int64]alert.Level
	kel, rw  int64
	rt1, rt2 int64

	admin, head1, head2          auth.User
	vol1a, vol1b, vol2           auth.User
	sri, rina, joko, wawan, oma  auth.User // sri, rina, oma rentan di RT1; joko warga biasa RT1; wawan rentan RT2
	dewi, tono, budi, familyNone auth.User // dewi keluarga sri (disetujui), tono (belum disetujui), budi serumah sri
}

func id(v int64) *int64 { return &v }

func setup(t *testing.T) *fixture {
	t.Helper()
	pool := dbtest.New(t)
	ctx := context.Background()
	if err := db.Migrate(ctx, pool, nil); err != nil {
		t.Fatal(err)
	}
	f := &fixture{pool: pool, levels: map[int64]alert.Level{}}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(pool.QueryRow(ctx, `INSERT INTO regions (kind, code, name, adm4, risk_level) VALUES ('kelurahan', '31.75.03.1001', 'Kampung Melayu', '31.75.03.1001', 'high') RETURNING id`).Scan(&f.kel))
	must(pool.QueryRow(ctx, `INSERT INTO regions (kind, code, name, parent_id, parent_kind) VALUES ('rw', '31.75.03.1001.RW01', 'RW 01', $1, 'kelurahan') RETURNING id`, f.kel).Scan(&f.rw))
	must(pool.QueryRow(ctx, `INSERT INTO regions (kind, code, name, parent_id, parent_kind, risk_level) VALUES ('rt', '31.75.03.1001.RW01.RT001', 'RT 001', $1, 'rw', 'high') RETURNING id`, f.rw).Scan(&f.rt1))
	must(pool.QueryRow(ctx, `INSERT INTO regions (kind, code, name, parent_id, parent_kind, risk_level) VALUES ('rt', '31.75.03.1001.RW01.RT002', 'RT 002', $1, 'rw', 'low') RETURNING id`, f.rw).Scan(&f.rt2))

	var hhSri int64
	must(pool.QueryRow(ctx, `INSERT INTO households (rt_id, name) VALUES ($1, 'Rumah Mbah Sri (Uji)') RETURNING id`, f.rt1).Scan(&hhSri))

	hash := strings.Repeat("x", 60) // bukan hash sungguhan; tes ini tidak masuk
	n := 0
	mk := func(name, role string, rt *int64, household *int64) auth.User {
		t.Helper()
		n++
		u := auth.User{Phone: fmt.Sprintf("+628000000%04d", n), FullName: name, Role: role, RTID: rt, HouseholdID: household, IsActive: true}
		must(pool.QueryRow(ctx, `
			INSERT INTO users (phone, password_hash, full_name, role, rt_id, household_id)
			VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`,
			u.Phone, hash, name, role, rt, household).Scan(&u.ID))
		return u
	}
	rt1, rt2 := id(f.rt1), id(f.rt2)
	f.admin = mk("Admin (Uji)", auth.RoleAdmin, nil, nil)
	f.head1 = mk("Ketua RT 1 (Uji)", auth.RoleRTHead, rt1, nil)
	f.head2 = mk("Ketua RT 2 (Uji)", auth.RoleRTHead, rt2, nil)
	f.vol1a = mk("Relawan Andi (Uji)", auth.RoleVolunteer, rt1, nil)
	f.vol1b = mk("Relawan Bima (Uji)", auth.RoleVolunteer, rt1, nil)
	f.vol2 = mk("Relawan Cici (Uji)", auth.RoleVolunteer, rt2, nil)
	f.sri = mk("Mbah Sri (Uji)", auth.RoleResident, rt1, &hhSri)
	f.budi = mk("Budi, cucu Mbah Sri (Uji)", auth.RoleResident, rt1, &hhSri)
	f.rina = mk("Bu Rina (Uji)", auth.RoleResident, rt1, nil)
	f.oma = mk("Oma Lien (Uji)", auth.RoleResident, rt1, nil)
	f.joko = mk("Pak Joko (Uji)", auth.RoleResident, rt1, nil)
	f.wawan = mk("Pak Wawan (Uji)", auth.RoleResident, rt2, nil)
	f.dewi = mk("Dewi (Uji)", auth.RoleFamily, nil, nil)
	f.tono = mk("Tono (Uji)", auth.RoleFamily, nil, nil)
	f.familyNone = mk("Keluarga lain (Uji)", auth.RoleFamily, nil, nil)

	vp := func(u auth.User, category string, canWalk, alone, single, preg bool) {
		t.Helper()
		_, err := pool.Exec(ctx, `
			INSERT INTO vulnerable_profiles (user_id, category, can_walk_alone, lives_alone, single_storey_house,
				pregnant_or_infant, assistance_note, landmark, home_location, consent_version, consent_given_at, consent_given_by)
			VALUES ($1, $2, $3, $4, $5, $6, 'catatan uji', 'patokan uji', ST_SetSRID(ST_MakePoint(106.86, -6.22), 4326), 'uji', now(), $1)`,
			u.ID, category, canWalk, alone, single, preg)
		must(err)
	}
	vp(f.sri, "elderly", false, true, true, false)       // 3 + 2 + 2 = 7
	vp(f.rina, "pregnant", true, false, false, true)     // 1
	vp(f.oma, "elderly", false, true, false, false)      // 5
	vp(f.wawan, "disability", false, false, true, false) // 3 (RT2 rawan rendah: rumah 1 lantai tidak dihitung)

	_, err := pool.Exec(ctx, `INSERT INTO family_links (watcher_id, resident_id, relationship, approved_at) VALUES ($1, $2, 'anak', now())`, f.dewi.ID, f.sri.ID)
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO family_links (watcher_id, resident_id, relationship) VALUES ($1, $2, 'keponakan')`, f.tono.ID, f.sri.ID)
	must(err)

	now := time.Now().UTC().Truncate(time.Second)
	f.clock = &now
	f.svc = NewService(pool, func(_ context.Context, regionID int64, _ time.Time) (alert.Level, error) {
		return f.levels[regionID], nil
	})
	f.svc.Now = func() time.Time { return *f.clock }
	return f
}

func (f *fixture) tick(d time.Duration) { *f.clock = f.clock.Add(d) }

func (f *fixture) logCount(t *testing.T) int {
	t.Helper()
	var n int
	if err := f.pool.QueryRow(context.Background(), `SELECT count(*) FROM vulnerable_access_logs`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func reasonOf(err error) string {
	var ae *AccessError
	if errors.As(err, &ae) {
		return ae.Reason
	}
	return ""
}

func TestListAccessByRoleAndLevel(t *testing.T) {
	t.Parallel()
	f := setup(t)
	ctx := context.Background()

	tests := []struct {
		name    string
		viewer  func() auth.User
		region  func() int64
		level   alert.Level
		deny    string // kode alasan 403, kosong bila berhasil
		locked  bool
		access  string
		entries int
	}{
		{"relawan saat Normal: terkunci", func() auth.User { return f.vol1a }, func() int64 { return f.rt1 }, alert.Normal, "", true, auth.DenyLevelBelowSiaga, 0},
		{"relawan saat Waspada: terkunci", func() auth.User { return f.vol1a }, func() int64 { return f.rt1 }, alert.Waspada, "", true, auth.DenyLevelBelowSiaga, 0},
		{"relawan saat Siaga: terbuka", func() auth.User { return f.vol1a }, func() int64 { return f.rt1 }, alert.Siaga, "", false, auth.AccessVolunteer, 3},
		{"relawan saat Awas: terbuka", func() auth.User { return f.vol1a }, func() int64 { return f.rt1 }, alert.Awas, "", false, auth.AccessVolunteer, 3},
		{"ketua RT saat Normal: terbuka", func() auth.User { return f.head1 }, func() int64 { return f.rt1 }, alert.Normal, "", false, auth.AccessRTHead, 3},
		{"admin: hanya jumlah", func() auth.User { return f.admin }, func() int64 { return f.rt1 }, alert.Awas, "", true, auth.DenyAdminCountsOnly, 0},
		{"relawan RT lain ditolak", func() auth.User { return f.vol2 }, func() int64 { return f.rt1 }, alert.Awas, auth.DenyOtherRT, false, "", 0},
		{"ketua RT lain ditolak", func() auth.User { return f.head2 }, func() int64 { return f.rt1 }, alert.Awas, auth.DenyOtherRT, false, "", 0},
		{"relawan meminta RW ditolak", func() auth.User { return f.vol1a }, func() int64 { return f.rw }, alert.Awas, auth.DenyOtherRT, false, "", 0},
		{"warga ditolak", func() auth.User { return f.joko }, func() int64 { return f.rt1 }, alert.Awas, DenyRoleNotAllowed, false, "", 0},
		{"keluarga ditolak", func() auth.User { return f.dewi }, func() int64 { return f.rt1 }, alert.Awas, DenyRoleNotAllowed, false, "", 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f.levels[f.rt1] = tt.level
			before := f.logCount(t)
			l, err := f.svc.List(ctx, tt.viewer(), tt.region())
			after := f.logCount(t)
			if tt.deny != "" {
				if reasonOf(err) != tt.deny {
					t.Fatalf("galat = %v, ingin penolakan %s", err, tt.deny)
				}
				if after != before {
					t.Errorf("penolakan tidak boleh menulis log (%d -> %d)", before, after)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if l.Locked != tt.locked || l.Access != tt.access || len(l.Entries) != tt.entries {
				t.Fatalf("locked=%v access=%s entries=%d, ingin %v %s %d", l.Locked, l.Access, len(l.Entries), tt.locked, tt.access, tt.entries)
			}
			// Jumlah tetap terlihat walau terkunci.
			if l.Summary.Vulnerable != 3 && tt.access != auth.DenyAdminCountsOnly {
				t.Errorf("ringkasan = %+v", l.Summary)
			}
			if l.Level != tt.level && tt.access != auth.DenyAdminCountsOnly {
				t.Errorf("level = %v", l.Level)
			}
			if want := before + len(l.Entries); after != want {
				t.Errorf("log akses = %d, ingin %d (satu baris per identitas yang dibuka)", after, want)
			}
		})
	}
}

func TestAdminCountsPerRT(t *testing.T) {
	t.Parallel()
	f := setup(t)
	ctx := context.Background()
	f.levels[f.rt1] = alert.Awas
	if _, err := f.svc.Report(ctx, f.sri, f.sri.ID, StatusNeedHelp, ""); err != nil {
		t.Fatal(err)
	}
	l, err := f.svc.List(ctx, f.admin, f.kel)
	if err != nil {
		t.Fatal(err)
	}
	if !l.Locked || len(l.Entries) != 0 || len(l.RTs) != 2 {
		t.Fatalf("admin: locked=%v entries=%d rts=%d", l.Locked, len(l.Entries), len(l.RTs))
	}
	if l.Summary.Vulnerable != 4 || l.Summary.NeedHelp != 1 || l.Summary.CannotWalkAlone != 3 {
		t.Errorf("ringkasan kelurahan = %+v", l.Summary)
	}
	if r := l.RTs[0]; r.Region.ID != f.rt1 || r.Level != alert.Awas || r.Summary.Vulnerable != 3 || r.Summary.NeedHelp != 1 {
		t.Errorf("RT 1 = %+v", r)
	}
	if r := l.RTs[1]; r.Region.ID != f.rt2 || r.Summary.Vulnerable != 1 {
		t.Errorf("RT 2 = %+v", r)
	}
	if f.logCount(t) != 0 {
		t.Error("ringkasan admin tidak membuka identitas, jadi tidak boleh ada log")
	}
}

func TestListScoreAndOrder(t *testing.T) {
	t.Parallel()
	f := setup(t)
	ctx := context.Background()
	f.levels[f.rt1] = alert.Siaga

	// Rina (skor profil 1) dan Joko (bukan warga rentan) meminta bantuan.
	if _, err := f.svc.Report(ctx, f.rina, f.rina.ID, StatusNeedHelp, "air sudah selutut"); err != nil {
		t.Fatal(err)
	}
	f.tick(time.Minute)
	if _, err := f.svc.Report(ctx, f.joko, f.joko.ID, StatusNeedHelp, ""); err != nil {
		t.Fatal(err)
	}
	l, err := f.svc.List(ctx, f.vol1a, f.rt1)
	if err != nil {
		t.Fatal(err)
	}
	type row struct {
		id     int64
		status string
		score  int
	}
	var got []row
	for _, e := range l.Entries {
		got = append(got, row{e.ResidentID, e.Status, e.Score.Total})
	}
	want := []row{
		{f.rina.ID, StatusNeedHelp, 6},  // 5 + hamil 1, lebih dulu meminta
		{f.joko.ID, StatusNeedHelp, 5},  // warga biasa, hanya butuh bantuan
		{f.sri.ID, StatusNoResponse, 7}, // tidak bisa berjalan 3 + sendiri 2 + rumah 1 lantai RT rawan 2
		{f.oma.ID, StatusNoResponse, 5}, // 3 + 2, rumah 2 lantai
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("daftar = %v, ingin %v", got, want)
	}
	if e := l.Entries[0]; e.Rank != 1 || e.Note != "air sudah selutut" || e.Phone == "" || e.Location == nil || e.RequestedAt == nil {
		t.Errorf("entri pertama kurang lengkap: %+v", e)
	}
	if l.Summary.Total != 4 || l.Summary.NeedHelp != 2 || l.Summary.NoResponse != 2 {
		t.Errorf("ringkasan = %+v", l.Summary)
	}

	// Setelah Joko aman, ia keluar dari daftar (bukan warga rentan).
	if _, err := f.svc.Report(ctx, f.joko, f.joko.ID, StatusSafe, ""); err != nil {
		t.Fatal(err)
	}
	l, err = f.svc.List(ctx, f.vol1a, f.rt1)
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Entries) != 3 {
		t.Errorf("Joko masih di daftar: %d entri", len(l.Entries))
	}
}

func TestReportStatus(t *testing.T) {
	t.Parallel()
	f := setup(t)
	ctx := context.Background()

	tests := []struct {
		name   string
		actor  func() auth.User
		target func() int64
		status string
		deny   string
		err    error
		want   string
	}{
		{"warga sendiri butuh bantuan", func() auth.User { return f.sri }, func() int64 { return f.sri.ID }, StatusNeedHelp, "", nil, StatusNeedHelp},
		{"tekan lagi tidak membuat permintaan baru", func() auth.User { return f.sri }, func() int64 { return f.sri.ID }, StatusNeedHelp, "", nil, StatusNeedHelp},
		{"keluarga disetujui menandai aman", func() auth.User { return f.dewi }, func() int64 { return f.sri.ID }, StatusSafe, "", nil, StatusSafe},
		{"anggota serumah meminta bantuan", func() auth.User { return f.budi }, func() int64 { return f.sri.ID }, StatusNeedHelp, "", nil, StatusNeedHelp},
		{"ketua RT menandai aman", func() auth.User { return f.head1 }, func() int64 { return f.sri.ID }, StatusSafe, "", nil, StatusSafe},
		{"keluarga belum disetujui ditolak", func() auth.User { return f.tono }, func() int64 { return f.sri.ID }, StatusSafe, auth.DenyNotPermitted, nil, ""},
		{"keluarga tanpa tautan ditolak", func() auth.User { return f.familyNone }, func() int64 { return f.sri.ID }, StatusSafe, auth.DenyNotPermitted, nil, ""},
		{"tetangga ditolak", func() auth.User { return f.joko }, func() int64 { return f.sri.ID }, StatusNeedHelp, auth.DenyNotPermitted, nil, ""},
		{"ketua RT lain ditolak", func() auth.User { return f.head2 }, func() int64 { return f.sri.ID }, StatusSafe, auth.DenyNotPermitted, nil, ""},
		{"relawan tidak menandai warga lain", func() auth.User { return f.vol1a }, func() int64 { return f.sri.ID }, StatusSafe, auth.DenyNotPermitted, nil, ""},
		{"keluarga menandai dirinya aman", func() auth.User { return f.dewi }, func() int64 { return f.dewi.ID }, StatusSafe, "", nil, StatusSafe},
		{"status tidak dikenal", func() auth.User { return f.sri }, func() int64 { return f.sri.ID }, "picked_up", "", ErrInvalidStatus, ""},
		{"warga tidak ada", func() auth.User { return f.sri }, func() int64 { return 99999 }, StatusSafe, "", ErrResidentNotFound, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f.tick(time.Minute)
			e, err := f.svc.Report(ctx, tt.actor(), tt.target(), tt.status, "")
			switch {
			case tt.deny != "":
				if reasonOf(err) != tt.deny {
					t.Fatalf("galat = %v, ingin penolakan %s", err, tt.deny)
				}
			case tt.err != nil:
				if !errors.Is(err, tt.err) {
					t.Fatalf("galat = %v, ingin %v", err, tt.err)
				}
			default:
				if err != nil {
					t.Fatal(err)
				}
				if e.Status != tt.want {
					t.Fatalf("status = %s, ingin %s", e.Status, tt.want)
				}
			}
		})
	}

	// Paling banyak satu permintaan terbuka, dan "aman" menutup permintaan.
	var open, cancelled, safe int
	err := f.pool.QueryRow(ctx, `
		SELECT count(*) FILTER (WHERE status IN ('need_help', 'being_picked_up')),
		       count(*) FILTER (WHERE status = 'cancelled'),
		       count(*) FILTER (WHERE status = 'safe')
		FROM safety_reports WHERE resident_id = $1`, f.sri.ID).Scan(&open, &cancelled, &safe)
	if err != nil {
		t.Fatal(err)
	}
	if open != 0 || cancelled != 2 || safe != 2 {
		t.Errorf("laporan Sri: terbuka %d, batal %d, aman %d; ingin 0, 2, 2", open, cancelled, safe)
	}

	// Status "aman" kedaluwarsa setelah StatusValidity.
	f.tick(StatusValidity + time.Minute)
	e, err := f.svc.Report(ctx, f.oma, f.oma.ID, StatusSafe, "")
	if err != nil || e.Status != StatusSafe {
		t.Fatalf("Oma aman: %v %v", e.Status, err)
	}
	f.tick(StatusValidity + time.Minute)
	f.levels[f.rt1] = alert.Siaga
	l, err := f.svc.List(ctx, f.vol1a, f.rt1)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range l.Entries {
		if e.Status != StatusNoResponse {
			t.Errorf("warga %d berstatus %s setelah 24 jam, ingin no_response", e.ResidentID, e.Status)
		}
	}

	if _, err := f.svc.Report(ctx, f.sri, f.sri.ID, StatusSafe, strings.Repeat("a", MaxNoteLength+1)); !errors.Is(err, ErrInvalidNote) {
		t.Errorf("catatan terlalu panjang: %v", err)
	}
}

func TestResidentDetailAccess(t *testing.T) {
	t.Parallel()
	f := setup(t)
	ctx := context.Background()

	tests := []struct {
		name   string
		viewer func() auth.User
		level  alert.Level
		deny   string
		logged bool
	}{
		{"warga sendiri, tanpa log", func() auth.User { return f.sri }, alert.Normal, "", false},
		{"keluarga disetujui", func() auth.User { return f.dewi }, alert.Normal, "", true},
		{"keluarga belum disetujui", func() auth.User { return f.tono }, alert.Awas, auth.DenyNotPermitted, false},
		{"ketua RT saat Normal", func() auth.User { return f.head1 }, alert.Normal, "", true},
		{"relawan saat Waspada", func() auth.User { return f.vol1a }, alert.Waspada, auth.DenyLevelBelowSiaga, false},
		{"relawan saat Siaga", func() auth.User { return f.vol1a }, alert.Siaga, "", true},
		{"relawan RT lain saat Awas", func() auth.User { return f.vol2 }, alert.Awas, auth.DenyOtherRT, false},
		{"admin", func() auth.User { return f.admin }, alert.Awas, auth.DenyAdminCountsOnly, false},
		{"tetangga", func() auth.User { return f.joko }, alert.Awas, auth.DenyNotPermitted, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f.levels[f.rt1] = tt.level
			before := f.logCount(t)
			e, level, err := f.svc.Resident(ctx, tt.viewer(), f.sri.ID)
			if tt.deny != "" {
				if reasonOf(err) != tt.deny {
					t.Fatalf("galat = %v, ingin %s", err, tt.deny)
				}
			} else {
				if err != nil {
					t.Fatal(err)
				}
				if e.ResidentID != f.sri.ID || e.Score.Total != 7 || level != tt.level {
					t.Errorf("entri = %+v, level %v", e, level)
				}
			}
			got := f.logCount(t) - before
			if (got == 1) != tt.logged || got > 1 {
				t.Errorf("baris log baru = %d, ingin dicatat=%v", got, tt.logged)
			}
		})
	}

	// Baris log berisi siapa, peran, aksi, dan level saat itu.
	var viewer int64
	var role, action, level string
	err := f.pool.QueryRow(ctx, `
		SELECT viewer_id, viewer_role, action, alert_level FROM vulnerable_access_logs
		WHERE resident_id = $1 ORDER BY id DESC LIMIT 1`, f.sri.ID).Scan(&viewer, &role, &action, &level)
	if err != nil {
		t.Fatal(err)
	}
	if viewer != f.vol1a.ID || role != auth.RoleVolunteer || action != "detail" || level != "siaga" {
		t.Errorf("log terakhir = %d %s %s %s", viewer, role, action, level)
	}
	// Log hanya bisa ditambah.
	if _, err := f.pool.Exec(ctx, `DELETE FROM vulnerable_access_logs`); err == nil {
		t.Error("log akses berhasil dihapus, padahal harus append-only")
	}
}

func TestClaimCompleteRelease(t *testing.T) {
	t.Parallel()
	f := setup(t)
	ctx := context.Background()

	// Di bawah Siaga relawan belum boleh mengklaim.
	f.levels[f.rt1] = alert.Waspada
	if _, err := f.svc.Claim(ctx, f.vol1a, f.sri.ID); reasonOf(err) != auth.DenyLevelBelowSiaga {
		t.Fatalf("klaim saat Waspada: %v", err)
	}
	f.levels[f.rt1] = alert.Siaga
	if _, err := f.svc.Claim(ctx, f.vol2, f.sri.ID); reasonOf(err) != auth.DenyOtherRT {
		t.Fatalf("klaim relawan RT lain: %v", err)
	}
	if _, err := f.svc.Claim(ctx, f.joko, f.sri.ID); reasonOf(err) != DenyRoleNotAllowed {
		t.Fatalf("klaim oleh warga: %v", err)
	}
	if _, err := f.svc.Claim(ctx, f.vol1a, f.joko.ID); !errors.Is(err, ErrNotInList) {
		t.Fatalf("klaim warga biasa yang tidak meminta: %v", err)
	}

	// Sri meminta bantuan, Andi mengklaim.
	if _, err := f.svc.Report(ctx, f.sri, f.sri.ID, StatusNeedHelp, ""); err != nil {
		t.Fatal(err)
	}
	f.tick(time.Minute)
	e, err := f.svc.Claim(ctx, f.vol1a, f.sri.ID)
	if err != nil {
		t.Fatal(err)
	}
	if e.Status != StatusBeingPickedUp || e.Volunteer == nil || e.Volunteer.ID != f.vol1a.ID || e.Score.Total != 12 {
		t.Fatalf("setelah klaim: %+v", e)
	}
	if e, err = f.svc.Claim(ctx, f.vol1a, f.sri.ID); err != nil || e.Status != StatusBeingPickedUp {
		t.Fatalf("klaim ulang oleh relawan yang sama harus idempoten: %v", err)
	}
	if _, err := f.svc.Claim(ctx, f.vol1b, f.sri.ID); !errors.Is(err, ErrAlreadyClaimed) {
		t.Fatalf("klaim kedua: %v", err)
	}
	if _, err := f.svc.Complete(ctx, f.vol1b, f.sri.ID); reasonOf(err) != DenyClaimedByOther {
		t.Fatalf("relawan lain menyelesaikan: %v", err)
	}
	if _, err := f.svc.Complete(ctx, f.vol2, f.sri.ID); reasonOf(err) != auth.DenyOtherRT {
		t.Fatalf("relawan RT lain menyelesaikan: %v", err)
	}
	// "Butuh bantuan" saat sedang dijemput tidak mengubah apa pun.
	if e, err = f.svc.Report(ctx, f.budi, f.sri.ID, StatusNeedHelp, ""); err != nil || e.Status != StatusBeingPickedUp {
		t.Fatalf("butuh bantuan saat dijemput: %v %v", e.Status, err)
	}

	// Andi menyerahkan ke relawan lain: kembali butuh bantuan.
	f.tick(time.Minute)
	if e, err = f.svc.Release(ctx, f.vol1a, f.sri.ID); err != nil || e.Status != StatusNeedHelp || e.Volunteer != nil {
		t.Fatalf("lepas klaim: %+v %v", e, err)
	}
	// Bima mengambil, lalu menyelesaikan; level yang turun tidak menghalangi.
	if _, err := f.svc.Claim(ctx, f.vol1b, f.sri.ID); err != nil {
		t.Fatal(err)
	}
	f.levels[f.rt1] = alert.Waspada
	f.tick(10 * time.Minute)
	if e, err = f.svc.Complete(ctx, f.vol1b, f.sri.ID); err != nil || e.Status != StatusPickedUp || e.ResolvedAt == nil {
		t.Fatalf("selesai: %+v %v", e, err)
	}
	if _, err := f.svc.Complete(ctx, f.vol1b, f.sri.ID); !errors.Is(err, ErrNotBeingPickedUp) {
		t.Fatalf("selesai dua kali: %v", err)
	}

	// Klaim warga yang belum merespons, lalu dilepas: kembali belum merespons.
	f.levels[f.rt1] = alert.Awas
	if e, err = f.svc.Claim(ctx, f.vol1a, f.oma.ID); err != nil || e.Status != StatusBeingPickedUp {
		t.Fatalf("klaim Oma: %+v %v", e, err)
	}
	f.tick(time.Minute)
	if e, err = f.svc.Release(ctx, f.vol1a, f.oma.ID); err != nil || e.Status != StatusNoResponse {
		t.Fatalf("lepas klaim Oma: %+v %v", e, err)
	}

	// Ketua RT boleh menyelesaikan klaim relawan mana pun di RT-nya.
	if _, err := f.svc.Claim(ctx, f.vol1a, f.rina.ID); err != nil {
		t.Fatal(err)
	}
	f.tick(time.Minute)
	if e, err = f.svc.Complete(ctx, f.head1, f.rina.ID); err != nil || e.Status != StatusPickedUp {
		t.Fatalf("ketua RT menyelesaikan: %+v %v", e, err)
	}
	// "Saya aman" saat sedang dijemput membatalkan klaim.
	if _, err := f.svc.Claim(ctx, f.vol1a, f.oma.ID); err != nil {
		t.Fatal(err)
	}
	f.tick(time.Minute)
	if e, err = f.svc.Report(ctx, f.oma, f.oma.ID, StatusSafe, ""); err != nil || e.Status != StatusSafe {
		t.Fatalf("aman saat dijemput: %+v %v", e, err)
	}
}

// TestConcurrentClaim memastikan dua relawan yang menekan "Saya yang jemput"
// bersamaan tidak sama-sama berhasil, baik untuk warga yang sudah meminta
// bantuan (baris dikunci) maupun yang belum merespons (indeks unik).
func TestConcurrentClaim(t *testing.T) {
	t.Parallel()
	f := setup(t)
	ctx := context.Background()
	f.levels[f.rt1] = alert.Awas

	for round := range 10 {
		for _, requested := range []bool{true, false} {
			if _, err := f.pool.Exec(ctx, `DELETE FROM safety_reports`); err != nil {
				t.Fatal(err)
			}
			if requested {
				if _, err := f.svc.Report(ctx, f.sri, f.sri.ID, StatusNeedHelp, ""); err != nil {
					t.Fatal(err)
				}
			}
			var wg sync.WaitGroup
			start := make(chan struct{})
			errs := make([]error, 2)
			for i, v := range []auth.User{f.vol1a, f.vol1b} {
				wg.Go(func() {
					<-start
					_, errs[i] = f.svc.Claim(ctx, v, f.sri.ID)
				})
			}
			close(start)
			wg.Wait()

			ok, lost := 0, 0
			for _, err := range errs {
				switch {
				case err == nil:
					ok++
				case errors.Is(err, ErrAlreadyClaimed):
					lost++
				default:
					t.Fatalf("putaran %d (meminta=%v): galat tak terduga %v", round, requested, err)
				}
			}
			if ok != 1 || lost != 1 {
				t.Fatalf("putaran %d (meminta=%v): berhasil %d, kalah %d; ingin 1 dan 1", round, requested, ok, lost)
			}
			var n int
			if err := f.pool.QueryRow(ctx, `SELECT count(*) FROM safety_reports WHERE status = 'being_picked_up'`).Scan(&n); err != nil {
				t.Fatal(err)
			}
			if n != 1 {
				t.Fatalf("putaran %d: %d baris sedang dijemput", round, n)
			}
		}
	}
}

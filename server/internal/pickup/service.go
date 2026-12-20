package pickup

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"taktertinggal/server/internal/alert"
	"taktertinggal/server/internal/auth"
)

// Galat yang dipetakan handler ke kode galat API.
var (
	ErrRegionNotFound   = errors.New("wilayah tidak ditemukan")
	ErrResidentNotFound = errors.New("warga tidak ditemukan")
	ErrInvalidStatus    = errors.New(`status harus "safe" (saya aman) atau "need_help" (butuh bantuan)`)
	ErrInvalidNote      = errors.New("catatan paling banyak 300 karakter")
	ErrAlreadyClaimed   = errors.New("warga ini sedang dijemput relawan lain")
	ErrNotBeingPickedUp = errors.New("warga ini tidak sedang dijemput")
	ErrNotInList        = errors.New("warga ini tidak ada di daftar jemput (bukan warga rentan terdaftar dan tidak meminta bantuan)")
)

// Alasan penolakan tambahan selain kode alasan auth.CanViewVulnerableIdentity.
const (
	DenyClaimedByOther = "claimed_by_other"
	DenyRoleNotAllowed = "role_not_allowed"
)

// AccessError berarti peran atau wilayah pengguna tidak boleh melakukan
// permintaan ini. Reason berisi kode alasan yang stabil.
type AccessError struct {
	Reason string
}

func (e *AccessError) Error() string {
	switch e.Reason {
	case auth.DenyOtherRT:
		return "hanya untuk RT tempat Anda bertugas"
	case auth.DenyAdminCountsOnly:
		return "admin kelurahan hanya melihat jumlah warga rentan, tanpa identitas"
	case auth.DenyLevelBelowSiaga:
		return "identitas warga rentan baru terbuka untuk relawan saat level Siaga atau Awas"
	case auth.DenyVolunteerWithoutRT:
		return "akun relawan belum terikat ke RT"
	case DenyClaimedByOther:
		return "warga ini sedang dijemput relawan lain"
	case DenyRoleNotAllowed:
		return "peran Anda tidak boleh melakukan ini"
	default:
		return "Anda tidak boleh melihat atau mengubah data warga ini"
	}
}

func deny(reason string) error { return &AccessError{Reason: reason} }

// MaxNoteLength sama dengan CHECK kolom safety_reports.note.
const MaxNoteLength = 300

// LevelFunc mengembalikan level siaga yang berlaku untuk sebuah wilayah.
type LevelFunc func(ctx context.Context, regionID int64, now time.Time) (alert.Level, error)

// AlertLevel membungkus alert.Store menjadi LevelFunc.
func AlertLevel(s *alert.Store) LevelFunc {
	return func(ctx context.Context, regionID int64, now time.Time) (alert.Level, error) {
		a, err := s.RegionAlert(ctx, regionID, now)
		return a.Current.Result.Level, err
	}
}

// Service menjalankan daftar jemput dan perubahan status.
type Service struct {
	pool  *pgxpool.Pool
	level LevelFunc
	// Now boleh diganti di tes.
	Now func() time.Time
}

func NewService(pool *pgxpool.Pool, level LevelFunc) *Service {
	return &Service{pool: pool, level: level, Now: time.Now}
}

func (s *Service) now() time.Time { return s.Now().UTC().Truncate(time.Microsecond) }

// Region adalah wilayah yang diminta.
type Region struct {
	ID            int64
	Kind          string
	Name          string
	RiskLevel     string
	LandslideZone bool
}

// Point adalah koordinat WGS 84.
type Point struct {
	Lat, Lon float64
}

// Person adalah nama pengguna lain tanpa data kontak.
type Person struct {
	ID       int64
	FullName string
}

// Entry adalah satu warga di daftar jemput beserta status dan skornya.
type Entry struct {
	Rank       int
	ResidentID int64
	FullName   string
	Phone      string
	RTID       *int64
	// Vulnerable bernilai true bila warga punya profil warga rentan (dengan
	// persetujuan). Warga lain hanya masuk daftar selama meminta bantuan.
	Vulnerable        bool
	Category          string
	CanWalkAlone      bool
	LivesAlone        bool
	SingleStoreyHouse bool
	PregnantOrInfant  bool
	AssistanceNote    string
	Landmark          string
	// Location adalah lokasi laporan terakhir, atau titik rumah.
	Location *Point

	Status string
	Note   string
	// RequestedAt terisi selama ada permintaan jemput terbuka.
	RequestedAt *time.Time
	ReportedAt  *time.Time
	ClaimedAt   *time.Time
	ResolvedAt  *time.Time
	Volunteer   *Person

	Score Score

	riskZone bool
}

// StatusAt adalah waktu status sekarang mulai berlaku.
func (e Entry) StatusAt() *time.Time {
	switch e.Status {
	case StatusBeingPickedUp:
		return e.ClaimedAt
	case StatusPickedUp:
		return e.ResolvedAt
	case StatusNoResponse:
		return nil
	}
	return e.ReportedAt
}

// Summary berisi jumlah tanpa identitas.
type Summary struct {
	Total           int
	Vulnerable      int
	CannotWalkAlone int
	NeedHelp        int
	BeingPickedUp   int
	PickedUp        int
	Safe            int
	NoResponse      int
}

func summarize(entries []Entry) Summary {
	var s Summary
	for _, e := range entries {
		s.Total++
		if e.Vulnerable {
			s.Vulnerable++
			if !e.CanWalkAlone {
				s.CannotWalkAlone++
			}
		}
		switch e.Status {
		case StatusNeedHelp:
			s.NeedHelp++
		case StatusBeingPickedUp:
			s.BeingPickedUp++
		case StatusPickedUp:
			s.PickedUp++
		case StatusSafe:
			s.Safe++
		default:
			s.NoResponse++
		}
	}
	return s
}

// RTSummary adalah ringkasan satu RT untuk admin kelurahan.
type RTSummary struct {
	Region  Region
	Level   alert.Level
	Summary Summary
}

// List adalah hasil daftar jemput untuk satu wilayah.
type List struct {
	Region Region
	Level  alert.Level
	// Locked bernilai true bila identitas tidak dibuka: Entries kosong dan
	// Access berisi alasannya.
	Locked  bool
	Access  string
	Summary Summary
	Entries []Entry
	// RTs hanya terisi untuk admin: ringkasan per RT di bawah wilayah itu.
	RTs         []RTSummary
	EvaluatedAt time.Time
}

// entrySelect membaca warga beserta profil rentan dan status yang berlaku.
// $1 adalah batas StatusValidity: laporan tertutup (aman, sudah dijemput,
// batal) yang lebih tua tidak dihitung lagi. Permintaan terbuka selalu
// menang atas laporan tertutup.
const entrySelect = `
SELECT u.id, u.full_name, u.phone, u.rt_id,
       coalesce(r.risk_level, 'low'), coalesce(r.landslide_zone, false),
       vp.user_id IS NOT NULL, coalesce(vp.category, ''),
       coalesce(vp.can_walk_alone, true), coalesce(vp.lives_alone, false),
       coalesce(vp.single_storey_house, false), coalesce(vp.pregnant_or_infant, false),
       coalesce(vp.assistance_note, ''), coalesce(vp.landmark, ''),
       ST_Y(coalesce(sr.location, vp.home_location)), ST_X(coalesce(sr.location, vp.home_location)),
       coalesce(sr.status, ''), coalesce(sr.note, ''),
       sr.created_at, sr.claimed_at, sr.resolved_at, sr.volunteer_id, v.full_name
FROM users u
LEFT JOIN regions r ON r.id = u.rt_id
LEFT JOIN vulnerable_profiles vp ON vp.user_id = u.id
LEFT JOIN LATERAL (
    SELECT s.status, s.note, s.location, s.created_at, s.claimed_at, s.resolved_at, s.volunteer_id
    FROM safety_reports s
    WHERE s.resident_id = u.id
      AND (s.status IN ('need_help', 'being_picked_up') OR coalesce(s.resolved_at, s.created_at) > $1)
    ORDER BY s.status IN ('need_help', 'being_picked_up') DESC,
             coalesce(s.resolved_at, s.created_at) DESC, s.id DESC
    LIMIT 1
) sr ON true
LEFT JOIN users v ON v.id = sr.volunteer_id
`

type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

func (s *Service) loadEntries(ctx context.Context, q querier, now time.Time, where string, args ...any) ([]Entry, error) {
	rows, err := q.Query(ctx, entrySelect+where, append([]any{now.Add(-StatusValidity)}, args...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Entry
	for rows.Next() {
		var e Entry
		var risk, status string
		var landslide bool
		var lat, lon *float64
		var reportedAt *time.Time
		var volID *int64
		var volName *string
		err := rows.Scan(&e.ResidentID, &e.FullName, &e.Phone, &e.RTID, &risk, &landslide,
			&e.Vulnerable, &e.Category, &e.CanWalkAlone, &e.LivesAlone, &e.SingleStoreyHouse,
			&e.PregnantOrInfant, &e.AssistanceNote, &e.Landmark, &lat, &lon,
			&status, &e.Note, &reportedAt, &e.ClaimedAt, &e.ResolvedAt, &volID, &volName)
		if err != nil {
			return nil, err
		}
		if lat != nil && lon != nil {
			e.Location = &Point{Lat: *lat, Lon: *lon}
		}
		e.riskZone = RiskZone(risk, landslide)
		e.ReportedAt = utcPtr(reportedAt)
		e.ClaimedAt = utcPtr(e.ClaimedAt)
		e.ResolvedAt = utcPtr(e.ResolvedAt)
		switch status {
		case StatusNeedHelp, StatusBeingPickedUp:
			e.Status = status
			e.RequestedAt = e.ReportedAt
		case StatusSafe, StatusPickedUp:
			e.Status = status
		default:
			// Tidak ada laporan yang berlaku, atau permintaan terakhir dibatalkan.
			e.Status = StatusNoResponse
			e.Note = ""
			e.ReportedAt, e.ClaimedAt, e.ResolvedAt = nil, nil, nil
		}
		if volID != nil && volName != nil && e.Status != StatusNoResponse {
			e.Volunteer = &Person{ID: *volID, FullName: *volName}
		}
		e.Score = Compute(e.factors())
		out = append(out, e)
	}
	return out, rows.Err()
}

func (e Entry) factors() Factors {
	f := Factors{NeedsHelp: e.Status == StatusNeedHelp || e.Status == StatusBeingPickedUp}
	if e.Vulnerable {
		f.CannotWalkAlone = !e.CanWalkAlone
		f.LivesAlone = e.LivesAlone
		f.SingleStoreyRiskZone = e.SingleStoreyHouse && e.riskZone
		f.PregnantOrInfant = e.PregnantOrInfant
	}
	return f
}

func utcPtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}

// listFilter memilih warga yang masuk daftar jemput: warga rentan terdaftar,
// ditambah warga lain selama permintaan jemputnya masih terbuka.
const listFilter = `
WHERE u.rt_id = ANY($2) AND u.is_active
  AND (vp.user_id IS NOT NULL OR sr.status IN ('need_help', 'being_picked_up'))`

// entry membaca satu warga aktif.
func (s *Service) entry(ctx context.Context, q querier, residentID int64, now time.Time) (Entry, error) {
	es, err := s.loadEntries(ctx, q, now, `WHERE u.id = $2 AND u.is_active`, residentID)
	if err != nil {
		return Entry{}, err
	}
	if len(es) == 0 {
		return Entry{}, ErrResidentNotFound
	}
	return es[0], nil
}

func (s *Service) region(ctx context.Context, id int64) (Region, error) {
	var r Region
	err := s.pool.QueryRow(ctx, `
		SELECT id, kind, name, risk_level, landslide_zone FROM regions WHERE id = $1`, id).
		Scan(&r.ID, &r.Kind, &r.Name, &r.RiskLevel, &r.LandslideZone)
	if errors.Is(err, pgx.ErrNoRows) {
		return Region{}, ErrRegionNotFound
	}
	return r, err
}

// rtsUnder mengembalikan semua RT di wilayah id (termasuk id sendiri bila RT).
func (s *Service) rtsUnder(ctx context.Context, id int64) ([]Region, error) {
	rows, err := s.pool.Query(ctx, `
		WITH RECURSIVE down AS (
			SELECT id, kind, code FROM regions WHERE id = $1
			UNION ALL
			SELECT r.id, r.kind, r.code FROM regions r JOIN down d ON r.parent_id = d.id
		)
		SELECT r.id, r.kind, r.name, r.risk_level, r.landslide_zone
		FROM down d JOIN regions r ON r.id = d.id
		WHERE d.kind = 'rt'
		ORDER BY d.code`, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Region, error) {
		var r Region
		err := row.Scan(&r.ID, &r.Kind, &r.Name, &r.RiskLevel, &r.LandslideZone)
		return r, err
	})
}

// levelOf mengembalikan level siaga RT; warga tanpa RT dianggap Normal.
func (s *Service) levelOf(ctx context.Context, rtID *int64, now time.Time) (alert.Level, error) {
	if rtID == nil {
		return alert.Normal, nil
	}
	return s.level(ctx, *rtID, now)
}

// List mengembalikan daftar jemput wilayah regionID untuk viewer.
//
//   - Admin kelurahan: wilayah apa pun, hanya jumlah per RT.
//   - Ketua RT: RT-nya sendiri, identitas terbuka kapan saja.
//   - Relawan: RT tugasnya, identitas terbuka saat Siaga atau Awas; di luar
//     itu daftar terkunci dan hanya jumlah yang tampil.
//   - Peran lain dan RT lain ditolak.
//
// Setiap identitas yang dibuka dicatat di vulnerable_access_logs sebelum
// datanya dikembalikan.
func (s *Service) List(ctx context.Context, viewer auth.User, regionID int64) (List, error) {
	now := s.now()
	switch viewer.Role {
	case auth.RoleAdmin, auth.RoleRTHead, auth.RoleVolunteer:
	default:
		return List{}, deny(DenyRoleNotAllowed)
	}
	reg, err := s.region(ctx, regionID)
	if err != nil {
		return List{}, err
	}
	if viewer.Role == auth.RoleAdmin {
		return s.adminList(ctx, reg, now)
	}
	if viewer.RTID == nil && viewer.Role == auth.RoleVolunteer {
		return List{}, deny(auth.DenyVolunteerWithoutRT)
	}
	if viewer.RTID == nil || *viewer.RTID != reg.ID || reg.Kind != "rt" {
		return List{}, deny(auth.DenyOtherRT)
	}

	level, err := s.level(ctx, reg.ID, now)
	if err != nil {
		return List{}, fmt.Errorf("level siaga RT %d: %w", reg.ID, err)
	}
	entries, err := s.loadEntries(ctx, s.pool, now, listFilter, []int64{reg.ID})
	if err != nil {
		return List{}, err
	}
	Sort(entries)
	out := List{Region: reg, Level: level, Summary: summarize(entries), Entries: []Entry{}, EvaluatedAt: now}

	// Keputusan untuk RT ini; ResidentID 0 berarti bukan data diri sendiri.
	d := auth.CanViewVulnerableIdentity(viewer, auth.VulnerableTarget{RTID: reg.ID}, level)
	if !d.Allowed {
		out.Locked, out.Access = true, d.Reason
		return out, nil
	}
	out.Access = d.Reason

	var logged []int64
	for _, e := range entries {
		ed := auth.CanViewVulnerableIdentity(viewer, auth.VulnerableTarget{ResidentID: e.ResidentID, RTID: reg.ID}, level)
		if !ed.Allowed {
			continue
		}
		if ed.Log {
			logged = append(logged, e.ResidentID)
		}
		out.Entries = append(out.Entries, e)
	}
	if err := s.logAccess(ctx, viewer, logged, &reg.ID, "list", level, now); err != nil {
		return List{}, err
	}
	return out, nil
}

func (s *Service) adminList(ctx context.Context, reg Region, now time.Time) (List, error) {
	rts, err := s.rtsUnder(ctx, reg.ID)
	if err != nil {
		return List{}, err
	}
	level, err := s.level(ctx, reg.ID, now)
	if err != nil {
		return List{}, fmt.Errorf("level siaga wilayah %d: %w", reg.ID, err)
	}
	ids := make([]int64, len(rts))
	for i, rt := range rts {
		ids[i] = rt.ID
	}
	entries, err := s.loadEntries(ctx, s.pool, now, listFilter, ids)
	if err != nil {
		return List{}, err
	}
	out := List{
		Region: reg, Level: level, Locked: true, Access: auth.DenyAdminCountsOnly,
		Summary: summarize(entries), Entries: []Entry{}, RTs: make([]RTSummary, 0, len(rts)),
		EvaluatedAt: now,
	}
	for _, rt := range rts {
		lv, err := s.level(ctx, rt.ID, now)
		if err != nil {
			return List{}, fmt.Errorf("level siaga RT %d: %w", rt.ID, err)
		}
		mine := slices.DeleteFunc(slices.Clone(entries), func(e Entry) bool { return e.RTID == nil || *e.RTID != rt.ID })
		out.RTs = append(out.RTs, RTSummary{Region: rt, Level: lv, Summary: summarize(mine)})
	}
	return out, nil
}

// logAccess menulis satu baris log per warga yang identitasnya dibuka.
func (s *Service) logAccess(ctx context.Context, viewer auth.User, residents []int64, regionID *int64, action string, level alert.Level, now time.Time) error {
	if len(residents) == 0 {
		return nil
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO vulnerable_access_logs (viewer_id, viewer_role, resident_id, region_id, action, alert_level, accessed_at)
		SELECT $1, $2, rid, $4, $5, $6, $7 FROM unnest($3::bigint[]) AS rid`,
		viewer.ID, viewer.Role, residents, regionID, action, level.String(), now)
	if err != nil {
		return fmt.Errorf("menulis log akses: %w", err)
	}
	return nil
}

// approvedFamily bernilai true bila watcher punya tautan keluarga yang sudah
// disetujui warga.
func (s *Service) approvedFamily(ctx context.Context, watcherID, residentID int64) (bool, error) {
	var ok bool
	err := s.pool.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM family_links
		               WHERE watcher_id = $1 AND resident_id = $2 AND approved_at IS NOT NULL)`,
		watcherID, residentID).Scan(&ok)
	return ok, err
}

func target(e Entry, approved bool) auth.VulnerableTarget {
	t := auth.VulnerableTarget{ResidentID: e.ResidentID, ApprovedFamily: approved}
	if e.RTID != nil {
		t.RTID = *e.RTID
	}
	return t
}

// Resident mengembalikan status, skor, dan identitas satu warga untuk
// viewer: warga sendiri, keluarga yang disetujui, ketua RT-nya, atau relawan
// RT-nya saat Siaga/Awas. Aksesnya dicatat (kecuali data sendiri).
func (s *Service) Resident(ctx context.Context, viewer auth.User, residentID int64) (Entry, alert.Level, error) {
	now := s.now()
	e, err := s.entry(ctx, s.pool, residentID, now)
	if err != nil {
		return Entry{}, 0, err
	}
	approved := false
	if viewer.ID != e.ResidentID {
		if approved, err = s.approvedFamily(ctx, viewer.ID, e.ResidentID); err != nil {
			return Entry{}, 0, err
		}
	}
	level, err := s.levelOf(ctx, e.RTID, now)
	if err != nil {
		return Entry{}, 0, err
	}
	d := auth.CanViewVulnerableIdentity(viewer, target(e, approved), level)
	if !d.Allowed {
		return Entry{}, 0, deny(d.Reason)
	}
	if d.Log {
		if err := s.logAccess(ctx, viewer, []int64{e.ResidentID}, e.RTID, "detail", level, now); err != nil {
			return Entry{}, 0, err
		}
	}
	return e, level, nil
}

// canReport: warga sendiri, anggota rumah tangga yang sama, keluarga yang
// disetujui, atau ketua RT warga itu.
func (s *Service) canReport(ctx context.Context, actor auth.User, e Entry, householdID *int64) (bool, error) {
	switch {
	case actor.ID == e.ResidentID:
		return true, nil
	case actor.HouseholdID != nil && householdID != nil && *actor.HouseholdID == *householdID:
		return true, nil
	case actor.Role == auth.RoleRTHead && actor.RTID != nil && e.RTID != nil && *actor.RTID == *e.RTID:
		return true, nil
	}
	return s.approvedFamily(ctx, actor.ID, e.ResidentID)
}

// Report mencatat tombol "Saya aman" (StatusSafe) atau "Butuh bantuan"
// (StatusNeedHelp) untuk warga residentID.
//
// "Butuh bantuan" saat permintaan masih terbuka tidak membuat permintaan
// baru. "Saya aman" menutup permintaan yang terbuka (termasuk yang sedang
// dijemput) lalu mencatat laporan aman.
func (s *Service) Report(ctx context.Context, actor auth.User, residentID int64, status, note string) (Entry, error) {
	if status != StatusSafe && status != StatusNeedHelp {
		return Entry{}, ErrInvalidStatus
	}
	if utf8.RuneCountInString(note) > MaxNoteLength {
		return Entry{}, ErrInvalidNote
	}
	now := s.now()
	e, err := s.entry(ctx, s.pool, residentID, now)
	if err != nil {
		return Entry{}, err
	}
	var household *int64
	if err := s.pool.QueryRow(ctx, `SELECT household_id FROM users WHERE id = $1`, residentID).Scan(&household); err != nil {
		return Entry{}, err
	}
	ok, err := s.canReport(ctx, actor, e, household)
	if err != nil {
		return Entry{}, err
	}
	if !ok {
		return Entry{}, deny(auth.DenyNotPermitted)
	}
	var notePtr *string
	if note != "" {
		notePtr = &note
	}

	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if status == StatusNeedHelp {
			// Indeks unik safety_reports_one_open_idx menjaga satu permintaan
			// terbuka per warga, juga saat dua anggota keluarga menekan
			// bersamaan.
			_, err := tx.Exec(ctx, `
				INSERT INTO safety_reports (resident_id, status, reported_by, note, created_at)
				VALUES ($1, 'need_help', $2, $3, $4)
				ON CONFLICT (resident_id) WHERE status IN ('need_help', 'being_picked_up') DO NOTHING`,
				residentID, actor.ID, notePtr, now)
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE safety_reports SET status = 'cancelled', resolved_at = greatest($2, created_at)
			WHERE resident_id = $1 AND status IN ('need_help', 'being_picked_up')`, residentID, now); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO safety_reports (resident_id, status, reported_by, note, created_at)
			VALUES ($1, 'safe', $2, $3, $4)`, residentID, actor.ID, notePtr, now)
		return err
	})
	if err != nil {
		return Entry{}, err
	}
	return s.entry(ctx, s.pool, residentID, now)
}

// openRequest adalah permintaan jemput terbuka yang sudah dikunci baris.
type openRequest struct {
	ID          int64
	Status      string
	VolunteerID *int64
	ReportedBy  *int64
}

func lockOpen(ctx context.Context, tx pgx.Tx, residentID int64) (*openRequest, error) {
	var r openRequest
	err := tx.QueryRow(ctx, `
		SELECT id, status, volunteer_id, reported_by FROM safety_reports
		WHERE resident_id = $1 AND status IN ('need_help', 'being_picked_up')
		FOR UPDATE`, residentID).Scan(&r.ID, &r.Status, &r.VolunteerID, &r.ReportedBy)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// Claim menjalankan "Saya yang jemput": relawan RT itu (saat Siaga/Awas)
// atau ketua RT-nya mengambil tugas menjemput warga residentID.
//
// Dua relawan yang menekan bersamaan tidak bisa sama-sama berhasil: baris
// permintaan dikunci (SELECT ... FOR UPDATE), dan bila belum ada permintaan,
// indeks unik permintaan terbuka menolak baris kedua. Yang kalah mendapat
// ErrAlreadyClaimed.
func (s *Service) Claim(ctx context.Context, actor auth.User, residentID int64) (Entry, error) {
	now := s.now()
	e, err := s.entry(ctx, s.pool, residentID, now)
	if err != nil {
		return Entry{}, err
	}
	if err := s.checkPickupActor(ctx, actor, e, now); err != nil {
		return Entry{}, err
	}
	if !e.Vulnerable && e.Status != StatusNeedHelp && e.Status != StatusBeingPickedUp {
		return Entry{}, ErrNotInList
	}

	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		// Paling banyak dua putaran: putaran kedua hanya terjadi bila baris
		// permintaan baru dibuat orang lain di antara SELECT dan INSERT.
		for range 2 {
			open, err := lockOpen(ctx, tx, residentID)
			if err != nil {
				return err
			}
			if open == nil {
				tag, err := tx.Exec(ctx, `
					INSERT INTO safety_reports (resident_id, status, reported_by, volunteer_id, created_at, claimed_at)
					VALUES ($1, 'being_picked_up', $2, $2, $3, $3)
					ON CONFLICT (resident_id) WHERE status IN ('need_help', 'being_picked_up') DO NOTHING`,
					residentID, actor.ID, now)
				if err != nil {
					return err
				}
				if tag.RowsAffected() == 1 {
					return nil
				}
				continue
			}
			if open.Status == StatusBeingPickedUp {
				if open.VolunteerID != nil && *open.VolunteerID == actor.ID {
					return nil // sudah diklaim relawan yang sama
				}
				return ErrAlreadyClaimed
			}
			_, err = tx.Exec(ctx, `
				UPDATE safety_reports
				SET status = 'being_picked_up', volunteer_id = $2, claimed_at = greatest($3, created_at)
				WHERE id = $1`, open.ID, actor.ID, now)
			return err
		}
		return ErrAlreadyClaimed
	})
	if err != nil {
		return Entry{}, err
	}
	return s.entry(ctx, s.pool, residentID, now)
}

// checkPickupActor memastikan actor relawan atau ketua RT yang boleh
// membuka identitas warga ini sekarang.
func (s *Service) checkPickupActor(ctx context.Context, actor auth.User, e Entry, now time.Time) error {
	if actor.Role != auth.RoleVolunteer && actor.Role != auth.RoleRTHead {
		return deny(DenyRoleNotAllowed)
	}
	if actor.ID == e.ResidentID {
		return deny(auth.DenyNotPermitted)
	}
	level, err := s.levelOf(ctx, e.RTID, now)
	if err != nil {
		return err
	}
	if d := auth.CanViewVulnerableIdentity(actor, target(e, false), level); !d.Allowed {
		return deny(d.Reason)
	}
	return nil
}

// sameRTHead bernilai true bila actor ketua RT warga e.
func sameRTHead(actor auth.User, e Entry) bool {
	return actor.Role == auth.RoleRTHead && actor.RTID != nil && e.RTID != nil && *actor.RTID == *e.RTID
}

// Complete menandai warga sudah dijemput. Hanya relawan yang mengklaim atau
// ketua RT warga itu. Tidak memeriksa level lagi supaya penjemputan yang
// sudah berjalan tetap bisa diselesaikan walau level turun.
func (s *Service) Complete(ctx context.Context, actor auth.User, residentID int64) (Entry, error) {
	return s.finish(ctx, actor, residentID, func(ctx context.Context, tx pgx.Tx, open *openRequest, now time.Time) error {
		_, err := tx.Exec(ctx, `
			UPDATE safety_reports SET status = 'picked_up', resolved_at = greatest($2, claimed_at)
			WHERE id = $1`, open.ID, now)
		return err
	})
}

// Release membatalkan klaim ("serahkan ke relawan lain"). Bila permintaan
// semula dari warga atau keluarganya, status kembali "butuh bantuan"; bila
// klaim dibuat relawan untuk warga yang belum merespons, permintaannya
// ditutup dan warga kembali "belum merespons".
func (s *Service) Release(ctx context.Context, actor auth.User, residentID int64) (Entry, error) {
	return s.finish(ctx, actor, residentID, func(ctx context.Context, tx pgx.Tx, open *openRequest, now time.Time) error {
		createdByClaim := open.ReportedBy != nil && open.VolunteerID != nil && *open.ReportedBy == *open.VolunteerID
		if createdByClaim {
			_, err := tx.Exec(ctx, `
				UPDATE safety_reports SET status = 'cancelled', resolved_at = greatest($2, claimed_at)
				WHERE id = $1`, open.ID, now)
			return err
		}
		_, err := tx.Exec(ctx, `
			UPDATE safety_reports SET status = 'need_help', volunteer_id = NULL, claimed_at = NULL
			WHERE id = $1`, open.ID)
		return err
	})
}

func (s *Service) finish(ctx context.Context, actor auth.User, residentID int64,
	apply func(context.Context, pgx.Tx, *openRequest, time.Time) error) (Entry, error) {
	if actor.Role != auth.RoleVolunteer && actor.Role != auth.RoleRTHead {
		return Entry{}, deny(DenyRoleNotAllowed)
	}
	now := s.now()
	e, err := s.entry(ctx, s.pool, residentID, now)
	if err != nil {
		return Entry{}, err
	}
	// Relawan dan ketua RT lain ditolak sebelum status warga dibaca, supaya
	// jawaban galat tidak membocorkan status warga RT lain.
	if actor.RTID == nil || e.RTID == nil || *actor.RTID != *e.RTID {
		return Entry{}, deny(auth.DenyOtherRT)
	}
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		open, err := lockOpen(ctx, tx, residentID)
		if err != nil {
			return err
		}
		if open == nil || open.Status != StatusBeingPickedUp {
			return ErrNotBeingPickedUp
		}
		mine := open.VolunteerID != nil && *open.VolunteerID == actor.ID
		if !mine && !sameRTHead(actor, e) {
			return deny(DenyClaimedByOther)
		}
		return apply(ctx, tx, open, now)
	})
	if err != nil {
		return Entry{}, err
	}
	return s.entry(ctx, s.pool, residentID, now)
}

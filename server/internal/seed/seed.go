// Package seed mengisi database dengan data demo Kelurahan Kampung Melayu.
//
// Semua orang, nomor HP, dan rumah tangga di sini REKAAN. Nomor HP memakai
// awalan +62 800 yang bukan nomor seluler. Tingkat rawan per RT juga contoh,
// bukan data resmi. Koordinat titik kumpul diambil dari OpenStreetMap.
package seed

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"taktertinggal/server/internal/password"
)

// DemoPassword adalah kata sandi DEMO untuk semua akun contoh. Sengaja
// diumumkan di README supaya juri bisa masuk. Jangan dipakai di akun sungguhan.
const DemoPassword = "demo1234"

// KampungMelayuAdm4 adalah kode wilayah BMKG Kelurahan Kampung Melayu,
// Kecamatan Jatinegara, Jakarta Timur.
const KampungMelayuAdm4 = "31.75.03.1001"

// ConsentVersion menandai teks persetujuan yang disetujui akun contoh.
const ConsentVersion = "demo-2026-12"

var ErrAlreadySeeded = errors.New("data demo Kampung Melayu sudah ada")

// Summary berisi jumlah baris yang dibuat.
type Summary struct {
	Regions            int
	AssemblyPoints     int
	Households         int
	Users              int
	VulnerableProfiles int
	FamilyLinks        int
	GoBagItems         int
	AlertLevels        int
}

type region struct {
	code, name, risk string
	landslide        bool
	rts              []region
}

// Tiga RW contoh dengan beberapa RT. RW 01 di tepi Kali Ciliwung dibuat paling rawan.
var rws = []region{
	{code: "RW01", name: "RW 01", risk: "high", rts: []region{
		{code: "RT001", name: "RT 001", risk: "high", landslide: true},
		{code: "RT002", name: "RT 002", risk: "high"},
		{code: "RT003", name: "RT 003", risk: "medium"},
	}},
	{code: "RW02", name: "RW 02", risk: "medium", rts: []region{
		{code: "RT001", name: "RT 001", risk: "medium"},
		{code: "RT002", name: "RT 002", risk: "low"},
	}},
	{code: "RW03", name: "RW 03", risk: "low", rts: []region{
		{code: "RT001", name: "RT 001", risk: "low"},
		{code: "RT002", name: "RT 002", risk: "medium"},
	}},
}

type assemblyPoint struct {
	name, facility string
	lat, lon       float64
}

// Koordinat dari OpenStreetMap (diambil 17 Des 2026 lewat Overpass API, titik
// tengah objek). Dipakai sebagai contoh, belum tentu titik kumpul resmi.
var assemblyPoints = []assemblyPoint{
	{"Kantor Kelurahan Kampung Melayu", "government_office", -6.2145445, 106.8596955}, // OSM way 155950964
	{"SMP Negeri 26 Jakarta", "school", -6.2149501, 106.8598490},                      // OSM way 153303452
	{"Masjid Jami Ittihaadul Ikhwan", "place_of_worship", -6.2162363, 106.8575150},    // OSM way 314061971
	{"Masjid Jami' Baitul Muhajirin", "place_of_worship", -6.2224167, 106.8654727},    // OSM way 482154660
}

type goBagItem struct{ key, label string }

var goBagItems = []goBagItem{
	{"documents", "Dokumen penting (KTP, KK, kartu BPJS) dalam plastik kedap air"},
	{"medicine", "Obat rutin dan kotak P3K"},
	{"water_food", "Air minum dan makanan siap santap untuk 3 hari"},
	{"flashlight", "Senter dan baterai cadangan"},
	{"powerbank", "Powerbank terisi penuh"},
	{"clothes", "Pakaian ganti dan jas hujan"},
	{"whistle", "Peluit"},
	{"cash", "Uang tunai secukupnya"},
}

type user struct {
	key, phone, name, role string
	rt                     string // kode RT relatif, misalnya RW01.RT001
	household              string
}

// Akun contoh. Nomor HP rekaan dengan awalan +62 800 (bukan nomor seluler).
var users = []user{
	{key: "admin", phone: "+6280000000001", name: "Admin Kelurahan (Demo)", role: "admin"},
	{key: "rt_rw01_rt001", phone: "+6280000000002", name: "Ketua RT 001/RW 01 (Demo)", role: "rt_head", rt: "RW01.RT001"},
	{key: "rt_rw02_rt001", phone: "+6280000000003", name: "Ketua RT 001/RW 02 (Demo)", role: "rt_head", rt: "RW02.RT001"},
	{key: "andi", phone: "+6280000000004", name: "Relawan Andi (Demo)", role: "volunteer", rt: "RW01.RT001"},
	{key: "rina", phone: "+6280000000005", name: "Relawan Rina (Demo)", role: "volunteer", rt: "RW01.RT002"},
	{key: "yusuf", phone: "+6280000000006", name: "Relawan Yusuf (Demo)", role: "volunteer", rt: "RW02.RT001"},
	{key: "budi", phone: "+6280000000010", name: "Pak Budi (Demo)", role: "resident", rt: "RW01.RT001", household: "Keluarga Budi (Demo)"},
	{key: "wati", phone: "+6280000000011", name: "Bu Wati (Demo)", role: "resident", rt: "RW01.RT001", household: "Keluarga Budi (Demo)"},
	{key: "sutinah", phone: "+6280000000012", name: "Mbah Sutinah (Demo)", role: "resident", rt: "RW01.RT002", household: "Rumah Mbah Sutinah (Demo)"},
	{key: "darto", phone: "+6280000000013", name: "Pak Darto (Demo)", role: "resident", rt: "RW01.RT003", household: "Keluarga Darto (Demo)"},
	{key: "karto", phone: "+6280000000014", name: "Mbah Karto (Demo)", role: "resident", rt: "RW02.RT001", household: "Rumah Mbah Karto (Demo)"},
	{key: "ningsih", phone: "+6280000000015", name: "Bu Ningsih (Demo)", role: "resident", rt: "RW02.RT002", household: "Keluarga Ningsih (Demo)"},
	{key: "dewi", phone: "+6280000000020", name: "Dewi, anak Mbah Sutinah (Demo)", role: "family"},
}

type vulnerable struct {
	user, category              string
	canWalk, alone, singleFloor bool
	pregnantOrInfant            bool
	assistance, landmark        string
	lat, lon                    float64 // titik perkiraan rekaan, dibulatkan 4 desimal
	consentBy                   string
}

var vulnerables = []vulnerable{
	{user: "wati", category: "pregnant", canWalk: true, singleFloor: true, pregnantOrInfant: true,
		assistance: "Hamil 8 bulan", landmark: "Gang buntu dekat musala (rekaan)",
		lat: -6.2209, lon: 106.8649, consentBy: "wati"},
	{user: "sutinah", category: "elderly", alone: true, singleFloor: true,
		assistance: "Perlu dipapah, pendengaran berkurang", landmark: "Rumah cat hijau di ujung gang (rekaan)",
		lat: -6.2216, lon: 106.8655, consentBy: "dewi"},
	{user: "darto", category: "disability", singleFloor: false,
		assistance: "Memakai kursi roda", landmark: "Lantai 2, tangga di samping warung (rekaan)",
		lat: -6.2196, lon: 106.8636, consentBy: "darto"},
	{user: "karto", category: "elderly", canWalk: true, alone: true, singleFloor: true,
		assistance: "Berjalan pelan memakai tongkat", landmark: "Seberang pos ronda (rekaan)",
		lat: -6.2163, lon: 106.8581, consentBy: "rt_rw02_rt001"},
	{user: "ningsih", category: "infant_care", canWalk: true, singleFloor: true, pregnantOrInfant: true,
		assistance: "Membawa bayi 4 bulan", landmark: "Rumah pagar biru (rekaan)",
		lat: -6.2171, lon: 106.8590, consentBy: "ningsih"},
}

// Exists bernilai true bila kelurahan demo sudah ada di database.
func Exists(ctx context.Context, pool *pgxpool.Pool) (bool, error) {
	var ok bool
	err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM regions WHERE adm4 = $1)`, KampungMelayuAdm4).Scan(&ok)
	return ok, err
}

// Reset mengosongkan semua tabel data aplikasi (skema tetap). Hanya untuk
// pengembangan.
func Reset(ctx context.Context, pool *pgxpool.Pool) error {
	_, err := pool.Exec(ctx, `TRUNCATE
		sessions, vulnerable_access_logs, safety_reports, go_bag_items, alert_levels,
		forecast_slots, forecast_fetch_status,
		bmkg_forecasts, vulnerable_profiles, family_links, users, households,
		assembly_points, regions
		RESTART IDENTITY`)
	return err
}

// Run mengisi data demo dalam satu transaksi. Mengembalikan ErrAlreadySeeded
// bila kelurahan demo sudah ada.
func Run(ctx context.Context, pool *pgxpool.Pool) (Summary, error) {
	var sum Summary

	exists, err := Exists(ctx, pool)
	if err != nil {
		return sum, err
	}
	if exists {
		return sum, ErrAlreadySeeded
	}

	// Satu hash untuk semua akun demo: kata sandinya memang sama dan publik,
	// dan bcrypt sengaja lambat.
	hash, err := password.Hash(DemoPassword)
	if err != nil {
		return sum, err
	}

	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		var err error
		sum, err = insertAll(ctx, tx, hash)
		return err
	})
	if err != nil {
		return Summary{}, err
	}
	return sum, nil
}

func insertAll(ctx context.Context, tx pgx.Tx, hash string) (Summary, error) {
	var sum Summary

	insertRegion := func(kind, code, name, risk string, landslide bool, parentID *int64, parentKind *string, adm4 *string) (int64, error) {
		var id int64
		err := tx.QueryRow(ctx, `
			INSERT INTO regions (kind, code, name, risk_level, landslide_zone, parent_id, parent_kind, adm4)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
			RETURNING id`,
			kind, code, name, risk, landslide, parentID, parentKind, adm4).Scan(&id)
		if err != nil {
			return 0, fmt.Errorf("wilayah %s: %w", code, err)
		}
		sum.Regions++
		return id, nil
	}

	// Wilayah: kelurahan -> RW -> RT.
	adm4 := KampungMelayuAdm4
	kelID, err := insertRegion("kelurahan", adm4, "Kampung Melayu", "high", false, nil, nil, &adm4)
	if err != nil {
		return sum, err
	}
	kelKind, rwKind := "kelurahan", "rw"
	rtIDs := map[string]int64{}
	for _, rw := range rws {
		rwCode := adm4 + "." + rw.code
		rwID, err := insertRegion("rw", rwCode, rw.name, rw.risk, rw.landslide, &kelID, &kelKind, nil)
		if err != nil {
			return sum, err
		}
		for _, rt := range rw.rts {
			id, err := insertRegion("rt", rwCode+"."+rt.code, rt.name, rt.risk, rt.landslide, &rwID, &rwKind, nil)
			if err != nil {
				return sum, err
			}
			rtIDs[rw.code+"."+rt.code] = id
		}
	}

	// Titik kumpul.
	for _, ap := range assemblyPoints {
		_, err := tx.Exec(ctx, `
			INSERT INTO assembly_points (region_id, name, facility_type, location, notes)
			VALUES ($1, $2, $3, ST_SetSRID(ST_MakePoint($4, $5), 4326), $6)`,
			kelID, ap.name, ap.facility, ap.lon, ap.lat,
			"Koordinat dari OpenStreetMap. Contoh untuk demo, bukan titik kumpul resmi.")
		if err != nil {
			return sum, fmt.Errorf("titik kumpul %s: %w", ap.name, err)
		}
		sum.AssemblyPoints++
	}

	// Rumah tangga dan akun.
	householdIDs := map[string]int64{}
	var householdOrder []string
	userIDs := map[string]int64{}
	for _, u := range users {
		var rtID, householdID *int64
		if u.rt != "" {
			id, ok := rtIDs[u.rt]
			if !ok {
				return sum, fmt.Errorf("akun %s: RT %s tidak dikenal", u.key, u.rt)
			}
			rtID = &id
		}
		if u.household != "" {
			id, ok := householdIDs[u.household]
			if !ok {
				err := tx.QueryRow(ctx,
					`INSERT INTO households (rt_id, name) VALUES ($1, $2) RETURNING id`,
					*rtID, u.household).Scan(&id)
				if err != nil {
					return sum, fmt.Errorf("rumah tangga %s: %w", u.household, err)
				}
				householdIDs[u.household] = id
				householdOrder = append(householdOrder, u.household)
				sum.Households++
			}
			householdID = &id
		}

		var id int64
		err := tx.QueryRow(ctx, `
			INSERT INTO users (phone, password_hash, full_name, role, rt_id, household_id)
			VALUES ($1, $2, $3, $4, $5, $6)
			RETURNING id`,
			u.phone, hash, u.name, u.role, rtID, householdID).Scan(&id)
		if err != nil {
			return sum, fmt.Errorf("akun %s: %w", u.key, err)
		}
		userIDs[u.key] = id
		sum.Users++
	}

	// Profil warga rentan beserta persetujuannya.
	for _, v := range vulnerables {
		_, err := tx.Exec(ctx, `
			INSERT INTO vulnerable_profiles (
				user_id, category, can_walk_alone, lives_alone, single_storey_house,
				pregnant_or_infant, assistance_note, landmark, home_location,
				consent_version, consent_given_at, consent_given_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8,
				ST_SetSRID(ST_MakePoint($9, $10), 4326), $11, now(), $12)`,
			userIDs[v.user], v.category, v.canWalk, v.alone, v.singleFloor,
			v.pregnantOrInfant, v.assistance, v.landmark, v.lon, v.lat,
			ConsentVersion, userIDs[v.consentBy])
		if err != nil {
			return sum, fmt.Errorf("profil rentan %s: %w", v.user, err)
		}
		sum.VulnerableProfiles++
	}

	// Dewi memantau ibunya, Mbah Sutinah, dan sudah disetujui.
	_, err = tx.Exec(ctx, `
		INSERT INTO family_links (watcher_id, resident_id, relationship, approved_at)
		VALUES ($1, $2, 'anak', now())`,
		userIDs["dewi"], userIDs["sutinah"])
	if err != nil {
		return sum, fmt.Errorf("relasi keluarga: %w", err)
	}
	sum.FamilyLinks++

	// Checklist tas siaga untuk tiap rumah tangga. Keluarga Budi sudah
	// mencentang sebagian.
	checked := map[string]bool{"documents": true, "medicine": true, "flashlight": true}
	for _, name := range householdOrder {
		hhID := householdIDs[name]
		for i, item := range goBagItems {
			isChecked := name == "Keluarga Budi (Demo)" && checked[item.key]
			var by *int64
			if isChecked {
				id := userIDs["budi"]
				by = &id
			}
			_, err := tx.Exec(ctx, `
				INSERT INTO go_bag_items (household_id, item_key, label, sort_order, is_checked, checked_by, checked_at)
				VALUES ($1, $2, $3, $4, $5, $6, CASE WHEN $5 THEN now() END)`,
				hhID, item.key, item.label, i+1, isChecked, by)
			if err != nil {
				return sum, fmt.Errorf("tas siaga %s: %w", name, err)
			}
			sum.GoBagItems++
		}
	}

	// Level awal: Normal hasil hitungan.
	_, err = tx.Exec(ctx, `
		INSERT INTO alert_levels (region_id, level, computed_level, source, reason)
		VALUES ($1, 'normal', 'normal', 'computed', 'Level awal data demo')`, kelID)
	if err != nil {
		return sum, fmt.Errorf("level awal: %w", err)
	}
	sum.AlertLevels++

	return sum, nil
}

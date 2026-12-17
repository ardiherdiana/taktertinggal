package seed

import (
	"context"
	"errors"
	"testing"

	"taktertinggal/server/internal/db"
	"taktertinggal/server/internal/dbtest"
	"taktertinggal/server/internal/password"
)

func TestSeed(t *testing.T) {
	pool := dbtest.New(t)
	ctx := context.Background()
	if err := db.Migrate(ctx, pool, nil); err != nil {
		t.Fatal(err)
	}

	sum, err := Run(ctx, pool)
	if err != nil {
		t.Fatalf("seed pertama: %v", err)
	}
	want := Summary{
		Regions: 11, AssemblyPoints: 4, Households: 5, Users: 13,
		VulnerableProfiles: 5, FamilyLinks: 1, GoBagItems: 40, AlertLevels: 1,
	}
	if sum != want {
		t.Errorf("ringkasan = %+v, ingin %+v", sum, want)
	}

	// Jumlah di database sama dengan ringkasan.
	counts := map[string]int{
		"regions": want.Regions, "assembly_points": want.AssemblyPoints,
		"households": want.Households, "users": want.Users,
		"vulnerable_profiles": want.VulnerableProfiles, "family_links": want.FamilyLinks,
		"go_bag_items": want.GoBagItems, "alert_levels": want.AlertLevels,
	}
	for table, n := range counts {
		var got int
		if err := pool.QueryRow(ctx, "SELECT count(*) FROM "+table).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != n {
			t.Errorf("jumlah baris %s = %d, ingin %d", table, got, n)
		}
	}

	// Setiap peran punya minimal satu akun.
	for _, role := range []string{"resident", "family", "volunteer", "rt_head", "admin"} {
		var n int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM users WHERE role = $1`, role).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n == 0 {
			t.Errorf("tidak ada akun dengan peran %s", role)
		}
	}

	// Kata sandi demo cocok dengan hash yang tersimpan.
	var hash string
	if err := pool.QueryRow(ctx, `SELECT password_hash FROM users WHERE phone = '+6280000000001'`).Scan(&hash); err != nil {
		t.Fatal(err)
	}
	if !password.Check(hash, DemoPassword) {
		t.Error("kata sandi demo tidak cocok dengan hash akun admin")
	}

	// Semua titik kumpul dan rumah warga rentan berada di dalam kotak batas
	// Kelurahan Kampung Melayu (bounding box OSM relation 5802251).
	const bbox = `ST_MakeEnvelope(106.8562954, -6.2250721, 106.8663740, -6.2119343, 4326)`
	var outside int
	err = pool.QueryRow(ctx, `
		SELECT (SELECT count(*) FROM assembly_points WHERE NOT ST_Within(location, `+bbox+`))
		     + (SELECT count(*) FROM vulnerable_profiles WHERE NOT ST_Within(home_location, `+bbox+`))`).Scan(&outside)
	if err != nil {
		t.Fatal(err)
	}
	if outside != 0 {
		t.Errorf("%d titik berada di luar Kampung Melayu", outside)
	}

	// Titik kumpul terdekat dari rumah Mbah Sutinah bisa dicari dengan PostGIS.
	var nearest string
	var meters float64
	err = pool.QueryRow(ctx, `
		SELECT ap.name, ST_Distance(ap.location::geography, vp.home_location::geography)
		FROM vulnerable_profiles vp
		JOIN users u ON u.id = vp.user_id
		CROSS JOIN LATERAL (
			SELECT name, location FROM assembly_points
			ORDER BY location <-> vp.home_location LIMIT 1
		) ap
		WHERE u.phone = '+6280000000012'`).Scan(&nearest, &meters)
	if err != nil {
		t.Fatal(err)
	}
	if meters <= 0 || meters > 2000 {
		t.Errorf("jarak titik kumpul terdekat = %.0f m, di luar dugaan", meters)
	}
	t.Logf("titik kumpul terdekat dari Mbah Sutinah: %s (%.0f m)", nearest, meters)

	// Seed kedua tidak menggandakan data.
	if _, err := Run(ctx, pool); !errors.Is(err, ErrAlreadySeeded) {
		t.Fatalf("seed kedua err = %v, ingin ErrAlreadySeeded", err)
	}

	// Reset lalu seed ulang berhasil dan id dimulai dari 1 lagi.
	if err := Reset(ctx, pool); err != nil {
		t.Fatalf("reset: %v", err)
	}
	if _, err := Run(ctx, pool); err != nil {
		t.Fatalf("seed setelah reset: %v", err)
	}
	var minID int64
	if err := pool.QueryRow(ctx, `SELECT min(id) FROM regions`).Scan(&minID); err != nil {
		t.Fatal(err)
	}
	if minID != 1 {
		t.Errorf("id wilayah pertama setelah reset = %d, ingin 1", minID)
	}
}

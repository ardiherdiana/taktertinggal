// Package pickup berisi menu Jemput: skor prioritas warga rentan per RT,
// kunci identitas Siaga/Awas, status "Saya aman / Butuh bantuan", dan klaim
// "Saya yang jemput" oleh relawan.
//
// Skor memakai aturan tetap (bukan AI) supaya relawan bisa membaca kenapa
// seorang warga ada di urutan atas.
package pickup

import (
	"cmp"
	"slices"
	"time"
)

// Bobot skor prioritas jemput dari docs/plan.md bagian C. Kategori
// kerentanan (lansia, difabel, dan seterusnya) sengaja tidak diberi poin
// sendiri: yang dinilai kebutuhannya saat evakuasi, supaya satu kondisi
// tidak dihitung dua kali.
const (
	PointsNeedsHelp            = 5 // menekan "Butuh bantuan" (atau sedang dijemput karenanya)
	PointsCannotWalkAlone      = 3 // tidak bisa berjalan sendiri
	PointsLivesAlone           = 2 // tinggal sendiri
	PointsSingleStoreyRiskZone = 2 // rumah satu lantai di RT rawan
	PointsPregnantOrInfant     = 1 // hamil atau mengurus bayi
)

// Kode faktor skor, stabil untuk client.
const (
	FactorNeedsHelp            = "needs_help"
	FactorCannotWalkAlone      = "cannot_walk_alone"
	FactorLivesAlone           = "lives_alone"
	FactorSingleStoreyRiskZone = "single_storey_risk_zone"
	FactorPregnantOrInfant     = "pregnant_or_infant"
)

// Rule adalah satu aturan skor beserta bobotnya.
type Rule struct {
	Code   string
	Label  string
	Points int
}

// Rules adalah semua aturan skor, urut dari bobot terbesar. Ditampilkan apa
// adanya di layar relawan.
var Rules = []Rule{
	{FactorNeedsHelp, "Butuh bantuan", PointsNeedsHelp},
	{FactorCannotWalkAlone, "Tidak bisa berjalan sendiri", PointsCannotWalkAlone},
	{FactorLivesAlone, "Tinggal sendiri", PointsLivesAlone},
	{FactorSingleStoreyRiskZone, "Rumah 1 lantai di zona rawan", PointsSingleStoreyRiskZone},
	{FactorPregnantOrInfant, "Hamil atau punya bayi", PointsPregnantOrInfant},
}

// MaxScore adalah skor tertinggi yang mungkin.
var MaxScore = func() int {
	n := 0
	for _, r := range Rules {
		n += r.Points
	}
	return n
}()

// Factors adalah masukan skor seorang warga.
type Factors struct {
	// NeedsHelp bernilai true selama ada permintaan jemput terbuka
	// (butuh bantuan atau sedang dijemput).
	NeedsHelp       bool
	CannotWalkAlone bool
	LivesAlone      bool
	// SingleStoreyRiskZone: rumah satu lantai dan RT-nya rawan (lihat
	// RiskZone).
	SingleStoreyRiskZone bool
	PregnantOrInfant     bool
}

// RiskZone menentukan apakah RT termasuk "zona rawan" untuk aturan rumah
// satu lantai: tingkat rawan sedang atau tinggi, atau zona longsor.
func RiskZone(riskLevel string, landslideZone bool) bool {
	return riskLevel == "medium" || riskLevel == "high" || landslideZone
}

// Score adalah skor prioritas beserta rinciannya.
type Score struct {
	Total int
	// Parts berisi aturan yang terpenuhi, urut seperti Rules.
	Parts []Rule
}

// Compute menghitung skor prioritas dari faktor-faktornya.
func Compute(f Factors) Score {
	met := map[string]bool{
		FactorNeedsHelp:            f.NeedsHelp,
		FactorCannotWalkAlone:      f.CannotWalkAlone,
		FactorLivesAlone:           f.LivesAlone,
		FactorSingleStoreyRiskZone: f.SingleStoreyRiskZone,
		FactorPregnantOrInfant:     f.PregnantOrInfant,
	}
	s := Score{Parts: []Rule{}}
	for _, r := range Rules {
		if met[r.Code] {
			s.Total += r.Points
			s.Parts = append(s.Parts, r)
		}
	}
	return s
}

// Status jemput seorang warga.
const (
	StatusNeedHelp      = "need_help"       // menekan "Butuh bantuan", belum ada relawan
	StatusBeingPickedUp = "being_picked_up" // relawan menekan "Saya yang jemput"
	StatusPickedUp      = "picked_up"       // sudah dijemput (24 jam terakhir)
	StatusSafe          = "safe"            // menekan "Saya aman" (24 jam terakhir)
	StatusNoResponse    = "no_response"     // belum ada status yang berlaku
)

// StatusValidity adalah masa berlaku status "aman" dan "sudah dijemput".
// Setelah lewat, warga kembali "belum merespons" untuk kejadian berikutnya.
// Permintaan yang masih terbuka berlaku sampai ditutup.
const StatusValidity = 24 * time.Hour

// groupRank menentukan kelompok urutan daftar jemput. Warga yang menekan
// "Butuh bantuan" selalu di atas warga yang belum merespons (dokumen konsep:
// "langsung naik ke urutan teratas"), walau skor profil warga diam lebih
// tinggi. Lalu yang sedang dijemput, yang sudah aman, dan yang sudah dijemput.
func groupRank(status string) int {
	switch status {
	case StatusNeedHelp:
		return 0
	case StatusNoResponse:
		return 1
	case StatusBeingPickedUp:
		return 2
	case StatusSafe:
		return 3
	default:
		return 4
	}
}

// Sort mengurutkan daftar jemput: kelompok status (groupRank), lalu skor tertinggi,
// lalu yang paling lama menunggu (permintaan paling awal), lalu id warga
// supaya urutannya stabil.
func Sort(entries []Entry) {
	slices.SortStableFunc(entries, func(a, b Entry) int {
		if c := cmp.Compare(groupRank(a.Status), groupRank(b.Status)); c != 0 {
			return c
		}
		if c := cmp.Compare(b.Score.Total, a.Score.Total); c != 0 {
			return c
		}
		if c := compareRequested(a.RequestedAt, b.RequestedAt); c != 0 {
			return c
		}
		return cmp.Compare(a.ResidentID, b.ResidentID)
	})
	for i := range entries {
		entries[i].Rank = i + 1
	}
}

// compareRequested: permintaan lebih awal di depan, tanpa permintaan paling
// belakang.
func compareRequested(a, b *time.Time) int {
	switch {
	case a == nil && b == nil:
		return 0
	case a == nil:
		return 1
	case b == nil:
		return -1
	}
	return a.Compare(*b)
}

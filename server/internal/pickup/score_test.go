package pickup

import (
	"slices"
	"testing"
	"time"
)

func TestCompute(t *testing.T) {
	tests := []struct {
		name  string
		f     Factors
		total int
		codes []string
	}{
		{"tanpa faktor", Factors{}, 0, nil},
		{"hanya butuh bantuan", Factors{NeedsHelp: true}, 5, []string{FactorNeedsHelp}},
		{"tidak bisa berjalan sendiri", Factors{CannotWalkAlone: true}, 3, []string{FactorCannotWalkAlone}},
		{"tinggal sendiri", Factors{LivesAlone: true}, 2, []string{FactorLivesAlone}},
		{"rumah 1 lantai di zona rawan", Factors{SingleStoreyRiskZone: true}, 2, []string{FactorSingleStoreyRiskZone}},
		{"hamil atau bayi", Factors{PregnantOrInfant: true}, 1, []string{FactorPregnantOrInfant}},
		{"contoh wireframe Mbah Sri", Factors{NeedsHelp: true, CannotWalkAlone: true, LivesAlone: true, SingleStoreyRiskZone: true}, 12,
			[]string{FactorNeedsHelp, FactorCannotWalkAlone, FactorLivesAlone, FactorSingleStoreyRiskZone}},
		{"contoh wireframe Bu Rina", Factors{NeedsHelp: true, PregnantOrInfant: true}, 6, []string{FactorNeedsHelp, FactorPregnantOrInfant}},
		{"belum merespons, lansia sendirian", Factors{CannotWalkAlone: true, LivesAlone: true}, 5, []string{FactorCannotWalkAlone, FactorLivesAlone}},
		{"semua faktor", Factors{true, true, true, true, true}, 13,
			[]string{FactorNeedsHelp, FactorCannotWalkAlone, FactorLivesAlone, FactorSingleStoreyRiskZone, FactorPregnantOrInfant}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := Compute(tt.f)
			if s.Total != tt.total {
				t.Errorf("total = %d, ingin %d", s.Total, tt.total)
			}
			var codes []string
			sum := 0
			for _, p := range s.Parts {
				codes = append(codes, p.Code)
				sum += p.Points
			}
			if !slices.Equal(codes, tt.codes) {
				t.Errorf("rincian = %v, ingin %v", codes, tt.codes)
			}
			if sum != s.Total {
				t.Errorf("jumlah rincian %d tidak sama dengan total %d", sum, s.Total)
			}
		})
	}
	if MaxScore != 13 {
		t.Errorf("MaxScore = %d, ingin 13", MaxScore)
	}
}

func TestRiskZone(t *testing.T) {
	tests := []struct {
		risk      string
		landslide bool
		want      bool
	}{
		{"low", false, false},
		{"low", true, true},
		{"medium", false, true},
		{"high", false, true},
		{"", false, false},
	}
	for _, tt := range tests {
		if got := RiskZone(tt.risk, tt.landslide); got != tt.want {
			t.Errorf("RiskZone(%q, %v) = %v, ingin %v", tt.risk, tt.landslide, got, tt.want)
		}
	}
}

func TestSort(t *testing.T) {
	t0 := time.Date(2026, 12, 21, 8, 0, 0, 0, time.UTC)
	at := func(m int) *time.Time { v := t0.Add(time.Duration(m) * time.Minute); return &v }
	entries := []Entry{
		{ResidentID: 1, Status: StatusPickedUp, Score: Score{Total: 10}},
		{ResidentID: 2, Status: StatusNoResponse, Score: Score{Total: 5}},
		{ResidentID: 3, Status: StatusNeedHelp, Score: Score{Total: 6}, RequestedAt: at(5)},
		{ResidentID: 4, Status: StatusBeingPickedUp, Score: Score{Total: 12}, RequestedAt: at(0)},
		{ResidentID: 5, Status: StatusNeedHelp, Score: Score{Total: 6}, RequestedAt: at(1)},
		{ResidentID: 6, Status: StatusSafe, Score: Score{Total: 3}},
		{ResidentID: 7, Status: StatusNeedHelp, Score: Score{Total: 12}, RequestedAt: at(9)},
		{ResidentID: 8, Status: StatusNoResponse, Score: Score{Total: 5}},
		{ResidentID: 9, Status: StatusNoResponse, Score: Score{Total: 9}},
	}
	Sort(entries)
	var got []int64
	for i, e := range entries {
		got = append(got, e.ResidentID)
		if e.Rank != i+1 {
			t.Errorf("rank %d = %d", i, e.Rank)
		}
	}
	// Butuh bantuan (skor, lalu yang paling lama menunggu), belum merespons
	// (skor, lalu id), sedang dijemput, aman, sudah dijemput.
	want := []int64{7, 5, 3, 9, 2, 8, 4, 6, 1}
	if !slices.Equal(got, want) {
		t.Errorf("urutan = %v, ingin %v", got, want)
	}
}

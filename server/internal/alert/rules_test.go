package alert

import (
	"strings"
	"testing"
)

func TestMatrixLevel(t *testing.T) {
	// Setiap baris: curah hujan, lalu level untuk rawan rendah, sedang, tinggi.
	tests := []struct {
		mm             float64
		low, med, high Level
		band           RainBand
	}{
		{0, Normal, Normal, Normal, BandLight},
		{19.9, Normal, Normal, Normal, BandLight},
		{20, Normal, Waspada, Waspada, BandModerate},
		{35, Normal, Waspada, Waspada, BandModerate},
		{49.9, Normal, Waspada, Waspada, BandModerate},
		{50, Waspada, Waspada, Siaga, BandHeavy},
		{99.9, Waspada, Waspada, Siaga, BandHeavy},
		{100, Waspada, Siaga, Awas, BandVeryHeavy},
		{150, Waspada, Siaga, Awas, BandVeryHeavy},
		{150.1, Siaga, Awas, Awas, BandExtreme},
		{400, Siaga, Awas, Awas, BandExtreme},
	}
	for _, tt := range tests {
		for _, c := range []struct {
			risk Risk
			want Level
		}{{RiskLow, tt.low}, {RiskMedium, tt.med}, {RiskHigh, tt.high}} {
			if got := MatrixLevel(tt.mm, c.risk); got != c.want {
				t.Errorf("MatrixLevel(%v, %s) = %s, ingin %s", tt.mm, c.risk, got, c.want)
			}
		}
		if got := BandOf(tt.mm); got != tt.band {
			t.Errorf("BandOf(%v) = %v, ingin %v", tt.mm, got, tt.band)
		}
	}
}

func lvl(l Level) *Level     { return &l }
func mmp(v float64) *float64 { return &v }

func reasonCodes(r Result) []string {
	out := make([]string, len(r.Reasons))
	for i, x := range r.Reasons {
		out[i] = x.Code
	}
	return out
}

func TestEvaluate(t *testing.T) {
	tests := []struct {
		name     string
		in       Input
		level    Level
		computed Level
		reasons  string // kode alasan dipisah koma, berurutan
	}{
		{
			name:  "cerah di wilayah rawan tinggi",
			in:    Input{RainfallMM: 2, HasForecast: true, Risk: RiskHigh},
			level: Normal, computed: Normal, reasons: "rainfall_matrix",
		},
		{
			name:  "hujan sedang di rawan sedang",
			in:    Input{RainfallMM: 25, HasForecast: true, Risk: RiskMedium},
			level: Waspada, computed: Waspada, reasons: "rainfall_matrix",
		},
		{
			name:  "petir menaikkan Normal ke Waspada",
			in:    Input{RainfallMM: 10, HasForecast: true, Thunderstorm: true, Risk: RiskLow},
			level: Waspada, computed: Waspada, reasons: "rainfall_matrix,thunderstorm",
		},
		{
			name:  "petir tidak menurunkan Siaga",
			in:    Input{RainfallMM: 60, HasForecast: true, Thunderstorm: true, Risk: RiskHigh},
			level: Siaga, computed: Siaga, reasons: "rainfall_matrix,thunderstorm",
		},
		{
			name: "dua hari lebat di zona longsor naik satu tingkat",
			in: Input{RainfallMM: 60, HasForecast: true, Risk: RiskMedium, LandslideZone: true,
				PrevDayRainfallMM: mmp(55)},
			level: Siaga, computed: Siaga, reasons: "rainfall_matrix,landslide_saturation",
		},
		{
			name: "kenaikan longsor berhenti di Awas",
			in: Input{RainfallMM: 200, HasForecast: true, Risk: RiskHigh, LandslideZone: true,
				PrevDayRainfallMM: mmp(120)},
			level: Awas, computed: Awas, reasons: "rainfall_matrix,landslide_saturation",
		},
		{
			name: "hari sebelumnya belum lebat",
			in: Input{RainfallMM: 60, HasForecast: true, Risk: RiskMedium, LandslideZone: true,
				PrevDayRainfallMM: mmp(49.9)},
			level: Waspada, computed: Waspada, reasons: "rainfall_matrix",
		},
		{
			name: "bukan zona longsor",
			in: Input{RainfallMM: 60, HasForecast: true, Risk: RiskMedium,
				PrevDayRainfallMM: mmp(80)},
			level: Waspada, computed: Waspada, reasons: "rainfall_matrix",
		},
		{
			name:  "data hari sebelumnya tidak ada",
			in:    Input{RainfallMM: 60, HasForecast: true, Risk: RiskMedium, LandslideZone: true},
			level: Waspada, computed: Waspada, reasons: "rainfall_matrix",
		},
		{
			name: "manual menaikkan",
			in: Input{RainfallMM: 25, HasForecast: true, Risk: RiskMedium, Manual: lvl(Awas),
				ManualReason: "Air Kali Ciliwung naik"},
			level: Awas, computed: Waspada, reasons: "rainfall_matrix,manual_raise",
		},
		{
			name:  "manual tidak bisa menurunkan",
			in:    Input{RainfallMM: 120, HasForecast: true, Risk: RiskHigh, Manual: lvl(Normal)},
			level: Awas, computed: Awas, reasons: "rainfall_matrix",
		},
		{
			name:  "belum ada prakiraan",
			in:    Input{Risk: RiskHigh},
			level: Normal, computed: Normal, reasons: "no_forecast",
		},
		{
			name:  "belum ada prakiraan tetapi dinaikkan manual",
			in:    Input{Risk: RiskHigh, Manual: lvl(Siaga)},
			level: Siaga, computed: Normal, reasons: "no_forecast,manual_raise",
		},
		{
			name:  "rawan tidak dikenal dianggap tinggi",
			in:    Input{RainfallMM: 50, HasForecast: true, Risk: "unknown"},
			level: Siaga, computed: Siaga, reasons: "rainfall_matrix",
		},
		{
			name:  "curah hujan negatif dianggap nol",
			in:    Input{RainfallMM: -5, HasForecast: true, Risk: RiskHigh},
			level: Normal, computed: Normal, reasons: "rainfall_matrix",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Evaluate(tt.in)
			if got.Level != tt.level || got.Computed != tt.computed {
				t.Errorf("level = %s (hitungan %s), ingin %s (hitungan %s)", got.Level, got.Computed, tt.level, tt.computed)
			}
			if codes := strings.Join(reasonCodes(got), ","); codes != tt.reasons {
				t.Errorf("alasan = %s, ingin %s", codes, tt.reasons)
			}
			for _, r := range got.Reasons {
				if r.Message == "" {
					t.Errorf("alasan %s tanpa pesan", r.Code)
				}
			}
		})
	}
}

func TestEvaluateMessages(t *testing.T) {
	got := Evaluate(Input{RainfallMM: 12.5, RainEstimated: true, HasForecast: true, Risk: RiskHigh})
	want := "Hujan 24 jam 12,5 mm (ringan atau tidak hujan, sebagian atau seluruhnya perkiraan dari kode cuaca BMKG) di wilayah rawan tinggi: Normal."
	if got.Reasons[0].Message != want {
		t.Errorf("pesan = %q\ningin  %q", got.Reasons[0].Message, want)
	}

	got = Evaluate(Input{RainfallMM: 60, HasForecast: true, Risk: RiskMedium, LandslideZone: true, PrevDayRainfallMM: mmp(70)})
	if msg := got.Reasons[1].Message; !strings.Contains(msg, "dari Waspada menjadi Siaga") || !strings.Contains(msg, "sebelumnya 70 mm") {
		t.Errorf("pesan longsor = %q", msg)
	}

	got = Evaluate(Input{HasForecast: true, Risk: RiskLow, Manual: lvl(Siaga), ManualReason: "  Tanggul bocor  "})
	if msg := got.Reasons[1].Message; msg != "Level dinaikkan manual menjadi Siaga oleh RT atau BPBD: Tanggul bocor." {
		t.Errorf("pesan manual = %q", msg)
	}
}

func TestLevelHelpers(t *testing.T) {
	for _, l := range []Level{Normal, Waspada, Siaga, Awas} {
		p, err := ParseLevel(l.String())
		if err != nil || p != l {
			t.Errorf("ParseLevel(%q) = %v, %v", l.String(), p, err)
		}
	}
	if _, err := ParseLevel("bahaya"); err == nil {
		t.Error("ParseLevel harus menolak level tidak dikenal")
	}
	if Siaga.Raise(5) != Awas || Normal.Raise(1) != Waspada {
		t.Error("Raise salah")
	}
	if Siaga.Label() != "Siaga" || Awas.String() != "awas" {
		t.Error("Label/String salah")
	}
}

func TestTasks(t *testing.T) {
	seen := map[string]bool{}
	for _, l := range []Level{Normal, Waspada, Siaga, Awas} {
		list := Tasks(l)
		if len(list) == 0 {
			t.Errorf("level %s tanpa tugas", l)
		}
		for _, task := range list {
			if !strings.HasPrefix(task.Key, l.String()+"_") || task.Text == "" {
				t.Errorf("tugas %+v tidak sesuai level %s", task, l)
			}
			if seen[task.Key] {
				t.Errorf("key tugas ganda: %s", task.Key)
			}
			seen[task.Key] = true
		}
	}
	// Salinan: mengubah hasil tidak mengubah daftar asli.
	list := Tasks(Awas)
	list[0].Text = "diubah"
	if Tasks(Awas)[0].Text == "diubah" {
		t.Error("Tasks harus mengembalikan salinan")
	}
	if Tasks(Level(9)) != nil {
		t.Error("level tidak dikenal harus tanpa tugas")
	}
}

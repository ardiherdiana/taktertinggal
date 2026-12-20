package alert

import (
	"fmt"
	"strconv"
	"strings"
)

// RainBand adalah kategori hujan 24 jam. Batasnya mengikuti kategori harian
// BMKG: ringan di bawah 20, sedang 20-50, lebat 50-100, sangat lebat
// 100-150, dan ekstrem di atas 150 mm/hari.
type RainBand int

const (
	BandLight     RainBand = iota // < 20 mm
	BandModerate                  // 20 sampai < 50 mm
	BandHeavy                     // 50 sampai < 100 mm
	BandVeryHeavy                 // 100 sampai 150 mm
	BandExtreme                   // > 150 mm
)

// HeavyRainMM adalah batas hujan lebat harian, dipakai aturan tanah jenuh.
const HeavyRainMM = 50.0

// BandOf menentukan kategori hujan 24 jam. Batas bawah tiap pita ikut pita
// itu (20 mm sudah sedang, 50 mm sudah lebat, 100 mm sudah sangat lebat),
// kecuali 150 mm yang masih sangat lebat karena matriks menulis "di atas
// 150 mm" untuk ekstrem.
func BandOf(mm float64) RainBand {
	switch {
	case mm < 20:
		return BandLight
	case mm < 50:
		return BandModerate
	case mm < 100:
		return BandHeavy
	case mm <= 150:
		return BandVeryHeavy
	default:
		return BandExtreme
	}
}

// Label mengembalikan nama kategori untuk penjelasan.
func (b RainBand) Label() string {
	switch b {
	case BandLight:
		return "ringan atau tidak hujan"
	case BandModerate:
		return "hujan sedang"
	case BandHeavy:
		return "hujan lebat"
	case BandVeryHeavy:
		return "hujan sangat lebat"
	default:
		return "hujan ekstrem"
	}
}

// matrix[pita][rawan] sesuai dokumen konsep dan docs/plan.md bagian C.
var matrix = [5][3]Level{
	//            rendah   sedang   tinggi
	BandLight:     {Normal, Normal, Normal},
	BandModerate:  {Normal, Waspada, Waspada},
	BandHeavy:     {Waspada, Waspada, Siaga},
	BandVeryHeavy: {Waspada, Siaga, Awas},
	BandExtreme:   {Siaga, Awas, Awas},
}

func riskIndex(r Risk) int {
	switch r {
	case RiskLow:
		return 0
	case RiskMedium:
		return 1
	default:
		// Tingkat rawan yang tidak dikenal dianggap tinggi: lebih baik
		// terlalu waspada daripada terlambat.
		return 2
	}
}

// MatrixLevel mengembalikan level dari matriks hujan 24 jam x tingkat rawan.
func MatrixLevel(mm float64, risk Risk) Level {
	return matrix[BandOf(mm)][riskIndex(risk)]
}

// Input adalah masukan mesin aturan untuk satu wilayah dan satu jendela 24 jam.
type Input struct {
	// RainfallMM adalah curah hujan 24 jam (tp, atau perkiraan dari kode cuaca).
	RainfallMM float64
	// RainEstimated bernilai true bila RainfallMM memuat perkiraan.
	RainEstimated bool
	// HasForecast bernilai false bila jendela sama sekali tidak punya slot.
	HasForecast bool
	// Thunderstorm bernilai true bila ada slot hujan petir di jendela.
	Thunderstorm  bool
	Risk          Risk
	LandslideZone bool
	// PrevDayRainfallMM adalah curah hujan 24 jam sebelum jendela. Nil bila
	// tidak ada datanya.
	PrevDayRainfallMM *float64
	// Manual adalah level yang ditetapkan RT atau BPBD dan masih berlaku.
	// Hanya bisa menaikkan, tidak pernah menurunkan hasil hitungan.
	Manual       *Level
	ManualReason string
}

// Kode alasan. Pesannya berbahasa Indonesia untuk ditampilkan ke warga.
const (
	ReasonRainfall    = "rainfall_matrix"
	ReasonNoForecast  = "no_forecast"
	ReasonThunder     = "thunderstorm"
	ReasonLandslide   = "landslide_saturation"
	ReasonManualRaise = "manual_raise"
)

// Reason menjelaskan satu langkah aturan yang dipakai.
type Reason struct {
	Code    string
	Message string
}

// Result adalah hasil mesin aturan.
type Result struct {
	// Level adalah level yang berlaku (hasil hitungan, atau lebih tinggi bila
	// dinaikkan manual).
	Level Level
	// Computed adalah hasil hitungan matriks beserta aturan tambahan.
	Computed Level
	// Matrix adalah hasil matriks saja.
	Matrix  Level
	Band    RainBand
	Reasons []Reason
}

// Evaluate menjalankan aturan level secara berurutan:
//
//  1. matriks hujan 24 jam x tingkat rawan;
//  2. hujan petir membuat level paling rendah Waspada;
//  3. hujan lebat (50 mm ke atas) dua hari berturut-turut di zona rawan
//     longsor menaikkan level satu tingkat, karena tanah sudah jenuh air;
//  4. level manual RT/BPBD dipakai bila lebih tinggi dari hasil hitungan.
func Evaluate(in Input) Result {
	rain := max(in.RainfallMM, 0)
	res := Result{Band: BandOf(rain)}
	res.Matrix = MatrixLevel(rain, in.Risk)
	level := res.Matrix

	risk := in.Risk
	if !risk.valid() {
		risk = RiskHigh
	}
	if in.HasForecast {
		src := ""
		if in.RainEstimated {
			src = ", sebagian atau seluruhnya perkiraan dari kode cuaca BMKG"
		}
		res.Reasons = append(res.Reasons, Reason{ReasonRainfall, fmt.Sprintf(
			"Hujan 24 jam %s mm (%s%s) di wilayah rawan %s: %s.",
			formatMM(rain), res.Band.Label(), src, risk.Label(), res.Matrix.Label())})
	} else {
		res.Reasons = append(res.Reasons, Reason{ReasonNoForecast,
			"Belum ada data prakiraan BMKG untuk 24 jam ini, jadi level belum memperhitungkan hujan."})
	}

	if in.Thunderstorm {
		msg := "Ada prakiraan hujan petir, jadi level paling rendah Waspada."
		if level < Waspada {
			msg = "Ada prakiraan hujan petir, jadi level naik menjadi Waspada."
		}
		level = level.AtLeast(Waspada)
		res.Reasons = append(res.Reasons, Reason{ReasonThunder, msg})
	}

	if in.LandslideZone && in.PrevDayRainfallMM != nil &&
		*in.PrevDayRainfallMM >= HeavyRainMM && rain >= HeavyRainMM {
		raised := level.Raise(1)
		res.Reasons = append(res.Reasons, Reason{ReasonLandslide, fmt.Sprintf(
			"Hujan lebat dua hari berturut-turut (sebelumnya %s mm, sekarang %s mm) di zona rawan longsor: tanah jenuh air, level naik dari %s menjadi %s.",
			formatMM(*in.PrevDayRainfallMM), formatMM(rain), level.Label(), raised.Label())})
		level = raised
	}
	res.Computed = level

	if in.Manual != nil && *in.Manual > level {
		msg := fmt.Sprintf("Level dinaikkan manual menjadi %s oleh RT atau BPBD", in.Manual.Label())
		if r := strings.TrimSpace(in.ManualReason); r != "" {
			msg += ": " + r
		}
		res.Reasons = append(res.Reasons, Reason{ReasonManualRaise, msg + "."})
		level = *in.Manual
	}
	res.Level = level
	return res
}

// formatMM menulis angka dengan koma desimal, misalnya 12,5.
func formatMM(v float64) string {
	return strings.Replace(strconv.FormatFloat(v, 'f', -1, 64), ".", ",", 1)
}

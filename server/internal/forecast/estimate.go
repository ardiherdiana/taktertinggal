package forecast

import (
	"strings"

	"taktertinggal/server/internal/bmkg"
)

// Intensity adalah kategori hujan menurut kode cuaca BMKG.
type Intensity int

const (
	IntensityNone Intensity = iota
	IntensityLight
	IntensityModerate
	IntensityHeavy
	IntensityThunderstorm
)

func (i Intensity) String() string {
	switch i {
	case IntensityLight:
		return "light"
	case IntensityModerate:
		return "moderate"
	case IntensityHeavy:
		return "heavy"
	case IntensityThunderstorm:
		return "thunderstorm"
	default:
		return "none"
	}
}

// Perkiraan curah hujan per slot 3 jam bila BMKG tidak mengirim tp.
//
// Dasar angka: Surat Edaran Deputi Bidang Meteorologi BMKG
// SE.3/DM/XII/2024 (jdih.bmkg.go.id) mendefinisikan hujan ringan 1-5 mm/jam
// (5-20 mm/hari), sedang 5-10 mm/jam (20-50 mm/hari), dan lebat 10-20 mm/jam
// (50-100 mm/hari). Hujan dalam satu slot prakiraan jarang turun terus-menerus
// selama 3 jam, jadi tiap slot dihitung sebagai satu jam hujan pada batas
// bawah intensitas per jamnya.
//
// Pemeriksaan silang: bila kedelapan slot dalam sehari berkode sama, jumlahnya
// jatuh di kategori harian BMKG yang sama (ringan 8 mm, sedang 40 mm, lebat
// 80 mm). Hujan petir tidak punya ambang mm di surat edaran itu ("hujan
// disertai kilat/petir dan angin kencang"); karena berasal dari awan
// konvektif yang biasanya deras dalam waktu singkat, nilainya disamakan
// dengan hujan lebat.
//
// Angka ini rancangan tim untuk mesin aturan, bukan data BMKG. Hasil yang
// memakainya selalu ditandai sebagai perkiraan.
const (
	EstimateLightMM        = 1.0
	EstimateModerateMM     = 5.0
	EstimateHeavyMM        = 10.0
	EstimateThunderstormMM = 10.0
)

// IntensityOf memetakan kode cuaca BMKG ke kategori hujan. Kode yang tidak
// ada di tabel BMKG tetapi bernilai 60 ke atas (misalnya 80 "Hujan Lokal"
// dari versi API lama) dibaca dari deskripsinya, dan dianggap hujan ringan
// bila deskripsinya tidak membantu.
func IntensityOf(code int, desc string) Intensity {
	switch {
	case bmkg.IsThunderstormCode(code):
		return IntensityThunderstorm
	case code == bmkg.WeatherHeavyRain:
		return IntensityHeavy
	case code == bmkg.WeatherModerateRain:
		return IntensityModerate
	case code == bmkg.WeatherLightRain, code == bmkg.WeatherLightRain2:
		return IntensityLight
	case code < 60:
		// Cerah sampai kabut, termasuk 17 (petir tanpa hujan).
		return IntensityNone
	}

	d := strings.ToLower(desc)
	switch {
	case strings.Contains(d, "petir"), strings.Contains(d, "thunder"):
		return IntensityThunderstorm
	case strings.Contains(d, "lebat"), strings.Contains(d, "heavy"):
		return IntensityHeavy
	case strings.Contains(d, "sedang"), strings.Contains(d, "moderate"):
		return IntensityModerate
	default:
		return IntensityLight
	}
}

// EstimateMM mengembalikan perkiraan curah hujan (mm) untuk satu slot 3 jam
// dari kode cuacanya.
func EstimateMM(s bmkg.Slot) float64 {
	switch IntensityOf(s.WeatherCode, s.WeatherDesc) {
	case IntensityLight:
		return EstimateLightMM
	case IntensityModerate:
		return EstimateModerateMM
	case IntensityHeavy:
		return EstimateHeavyMM
	case IntensityThunderstorm:
		return EstimateThunderstormMM
	default:
		return 0
	}
}

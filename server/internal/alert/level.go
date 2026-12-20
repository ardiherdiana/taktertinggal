// Package alert berisi mesin aturan level siaga: matriks curah hujan 24 jam
// dikali tingkat rawan wilayah, aturan tambahan (hujan petir, tanah jenuh di
// zona longsor, kenaikan manual), dan tugas keluarga untuk tiap level.
//
// Semua aturan tetap (bukan AI) supaya setiap level bisa dijelaskan ke warga
// dan diuji. Ambangnya rancangan tim, bukan peringatan resmi BMKG.
package alert

import "fmt"

// Level siaga, urut dari paling rendah. Nilai teksnya sama dengan kolom
// level di tabel alert_levels.
type Level int

const (
	Normal Level = iota
	Waspada
	Siaga
	Awas
)

var levelNames = [...]string{"normal", "waspada", "siaga", "awas"}
var levelLabels = [...]string{"Normal", "Waspada", "Siaga", "Awas"}

// String mengembalikan nama level di database dan API, misalnya "siaga".
func (l Level) String() string {
	if l < Normal || l > Awas {
		return fmt.Sprintf("level(%d)", int(l))
	}
	return levelNames[l]
}

// Label mengembalikan nama level untuk tampilan, misalnya "Siaga".
func (l Level) Label() string {
	if l < Normal || l > Awas {
		return l.String()
	}
	return levelLabels[l]
}

// Raise menaikkan level sebanyak n tingkat, paling tinggi Awas.
func (l Level) Raise(n int) Level { return min(l+Level(n), Awas) }

// AtLeast mengembalikan level yang lebih tinggi di antara l dan floor.
func (l Level) AtLeast(floor Level) Level { return max(l, floor) }

// ParseLevel membaca nama level dari database atau API.
func ParseLevel(s string) (Level, error) {
	for i, n := range levelNames {
		if s == n {
			return Level(i), nil
		}
	}
	return Normal, fmt.Errorf("level siaga tidak dikenal: %q", s)
}

// Risk adalah tingkat rawan wilayah, sama dengan kolom regions.risk_level.
type Risk string

const (
	RiskLow    Risk = "low"
	RiskMedium Risk = "medium"
	RiskHigh   Risk = "high"
)

func (r Risk) valid() bool { return r == RiskLow || r == RiskMedium || r == RiskHigh }

// Label mengembalikan tingkat rawan untuk tampilan.
func (r Risk) Label() string {
	switch r {
	case RiskLow:
		return "rendah"
	case RiskMedium:
		return "sedang"
	case RiskHigh:
		return "tinggi"
	default:
		return string(r)
	}
}

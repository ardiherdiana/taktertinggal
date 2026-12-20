package auth

import (
	"sync"
	"time"
)

// limiter menghitung percobaan masuk yang gagal per nomor HP dalam jendela
// waktu tetap, untuk menghambat tebakan kata sandi. Disimpan di memori:
// cukup untuk satu instance server, dan hilang saat server dimulai ulang.
type limiter struct {
	mu     sync.Mutex
	max    int
	window time.Duration
	hits   map[string]*attempts
}

type attempts struct {
	count int
	start time.Time
}

func newLimiter(max int, window time.Duration) *limiter {
	return &limiter{max: max, window: window, hits: map[string]*attempts{}}
}

// blocked mengembalikan sisa waktu tunggu bila key sudah mencapai batas.
func (l *limiter) blocked(key string, now time.Time) (time.Duration, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	a, ok := l.hits[key]
	if !ok {
		return 0, false
	}
	if now.Sub(a.start) >= l.window {
		delete(l.hits, key)
		return 0, false
	}
	if a.count >= l.max {
		return a.start.Add(l.window).Sub(now), true
	}
	return 0, false
}

// fail mencatat satu percobaan gagal.
func (l *limiter) fail(key string, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	// Bersihkan entri lama sesekali supaya peta tidak tumbuh terus.
	if len(l.hits) > 10000 {
		for k, a := range l.hits {
			if now.Sub(a.start) >= l.window {
				delete(l.hits, k)
			}
		}
	}
	a, ok := l.hits[key]
	if !ok || now.Sub(a.start) >= l.window {
		l.hits[key] = &attempts{count: 1, start: now}
		return
	}
	a.count++
}

// reset menghapus catatan key setelah masuk berhasil.
func (l *limiter) reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.hits, key)
}

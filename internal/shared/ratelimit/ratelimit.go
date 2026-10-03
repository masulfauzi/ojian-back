// Package ratelimit adalah pembatas jendela tetap in-memory (per instance), misalnya untuk
// percobaan token yang salah.
package ratelimit

import (
	"sync"
	"time"
)

type window struct {
	count   int
	resetAt time.Time
}

type Limiter struct {
	mu     sync.Mutex
	max    int
	period time.Duration
	hits   map[string]*window
	now    func() time.Time
}

// New membuat pembatas yang mengizinkan max kejadian per period untuk setiap kunci.
func New(max int, period time.Duration) *Limiter {
	return &Limiter{max: max, period: period, hits: map[string]*window{}, now: time.Now}
}

// Exceeded bernilai true bila kunci sudah mencapai batas pada jendela saat ini (tanpa mencatat).
func (l *Limiter) Exceeded(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	w, ok := l.hits[key]
	return ok && l.now().Before(w.resetAt) && w.count >= l.max
}

// Hit mencatat satu kejadian untuk kunci.
func (l *Limiter) Hit(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	w, ok := l.hits[key]
	if !ok || !now.Before(w.resetAt) {
		w = &window{resetAt: now.Add(l.period)}
		l.hits[key] = w
	}
	w.count++
	if len(l.hits) > 10000 { // bersihkan jendela kedaluwarsa agar map tidak tumbuh tanpa batas
		for k, v := range l.hits {
			if !now.Before(v.resetAt) {
				delete(l.hits, k)
			}
		}
	}
}

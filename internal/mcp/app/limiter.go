package app

import (
	"sync"
	"time"
)

// Limiter is a small in-memory sliding-window limiter (per process).
type Limiter struct {
	mu   sync.Mutex
	hits map[string][]time.Time
	now  func() time.Time
}

func NewLimiter(now func() time.Time) *Limiter {
	if now == nil {
		now = time.Now
	}
	return &Limiter{hits: make(map[string][]time.Time), now: now}
}

// Allow records a hit and reports whether key is still within limit hits per window.
func (l *Limiter) Allow(key string, limit int, window time.Duration) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	cut := now.Add(-window)
	cur := l.hits[key][:0]
	for _, t := range l.hits[key] {
		if t.After(cut) {
			cur = append(cur, t)
		}
	}
	if len(cur) >= limit {
		l.hits[key] = cur
		return false
	}
	l.hits[key] = append(cur, now)
	if len(l.hits) > 50000 {
		for k, v := range l.hits {
			if len(v) == 0 || !v[len(v)-1].After(cut) {
				delete(l.hits, k)
			}
		}
	}
	return true
}

// Count returns hits within the window without recording one.
func (l *Limiter) Count(key string, window time.Duration) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	cut := l.now().Add(-window)
	n := 0
	for _, t := range l.hits[key] {
		if t.After(cut) {
			n++
		}
	}
	return n
}

// Reset clears a key (e.g. after a successful login).
func (l *Limiter) Reset(key string) {
	l.mu.Lock()
	delete(l.hits, key)
	l.mu.Unlock()
}

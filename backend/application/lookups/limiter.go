package lookups

import (
	"sync"
	"time"
)

// Limiter allows n calls per key in any window, sliding. It lives in
// memory: each API instance counts its own.
type Limiter struct {
	mu     sync.Mutex
	n      int
	window time.Duration
	now    func() time.Time
	calls  map[string][]time.Time
}

func NewLimiter(n int, window time.Duration, now func() time.Time) *Limiter {
	return &Limiter{n: n, window: window, now: now, calls: map[string][]time.Time{}}
}

// Allow counts a call for key and says whether it may go ahead.
func (l *Limiter) Allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	t := l.now()
	recent := l.calls[key][:0]
	for _, c := range l.calls[key] {
		if t.Sub(c) < l.window {
			recent = append(recent, c)
		}
	}
	if len(recent) >= l.n {
		l.calls[key] = recent
		return false
	}
	l.calls[key] = append(recent, t)
	return true
}

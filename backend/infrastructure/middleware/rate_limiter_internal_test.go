package middleware

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

// A key whose window has ended is forgotten: a client that changes its key
// on every attempt (another IP each time) must not grow the map for ever.
func TestIPRateLimiter_forgetsKeysWhoseWindowEnded(t *testing.T) {
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	l := NewIPRateLimiter(3, time.Minute)
	l.now = func() time.Time { return now }
	for i := 0; i < 1000; i++ {
		l.Allow(fmt.Sprintf("10.0.%d.%d", i/256, i%256))
	}
	assert.Len(t, l.attempts, 1000)

	now = now.Add(2 * time.Minute)
	l.Allow("203.0.113.7")

	assert.Len(t, l.attempts, 1, "only the new key's window is still open")
}

func TestIPRateLimiter_keepsKeysWhoseWindowIsOpen(t *testing.T) {
	t0 := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	now := t0
	l := NewIPRateLimiter(1, time.Minute)
	l.now = func() time.Time { return now }
	l.Allow("203.0.113.1") // window ends t0+60s
	now = t0.Add(50 * time.Second)
	l.Allow("203.0.113.2") // window ends t0+110s

	now = t0.Add(70 * time.Second)
	l.Allow("203.0.113.3")

	assert.NotContains(t, l.attempts, "203.0.113.1")
	assert.Contains(t, l.attempts, "203.0.113.2")
	assert.False(t, l.Allow("203.0.113.2"), "its spent budget is kept until its window ends")
}

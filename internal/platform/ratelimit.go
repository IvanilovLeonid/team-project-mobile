package platform

import (
	"sync"
	"time"
)

// RateLimiter is a fixed-window, in-memory limiter. It is intentionally
// per-process: with several API instances the effective limit is multiplied by
// the instance count. This residual risk is documented in docs/threat-model.md.
type RateLimiter struct {
	mu        sync.Mutex
	attempts  map[string]*rateEntry
	max       int
	window    time.Duration
	now       func() time.Time
	lastSweep time.Time
}

type rateEntry struct {
	count   int
	resetAt time.Time
}

// NewRateLimiter creates a limiter that allows max attempts per window.
func NewRateLimiter(max int, window time.Duration) *RateLimiter {
	return NewRateLimiterWithClock(max, window, time.Now)
}

// NewRateLimiterWithClock is NewRateLimiter with an injectable clock for tests.
func NewRateLimiterWithClock(max int, window time.Duration, now func() time.Time) *RateLimiter {
	if max <= 0 {
		max = 1
	}
	if window <= 0 {
		window = time.Minute
	}
	if now == nil {
		now = time.Now
	}
	return &RateLimiter{
		attempts: make(map[string]*rateEntry),
		max:      max,
		window:   window,
		now:      now,
	}
}

// Allow records one attempt for key. It returns false together with the time
// remaining in the current window when the limit is reached.
func (l *RateLimiter) Allow(key string) (bool, time.Duration) {
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()

	l.sweepLocked(now)

	entry, ok := l.attempts[key]
	if !ok || !now.Before(entry.resetAt) {
		entry = &rateEntry{count: 0, resetAt: now.Add(l.window)}
		l.attempts[key] = entry
	}
	if entry.count >= l.max {
		retry := entry.resetAt.Sub(now)
		if retry <= 0 {
			retry = time.Second
		}
		return false, retry
	}
	entry.count++
	return true, 0
}

// Reset clears the counter for a key, for example after a successful login.
func (l *RateLimiter) Reset(key string) {
	l.mu.Lock()
	delete(l.attempts, key)
	l.mu.Unlock()
}

// Cleanup removes expired entries. It is called opportunistically by Allow and
// is exported so tests can exercise it directly.
func (l *RateLimiter) Cleanup() {
	l.mu.Lock()
	l.sweepLocked(l.now())
	l.mu.Unlock()
}

func (l *RateLimiter) sweepLocked(now time.Time) {
	if !l.lastSweep.IsZero() && now.Sub(l.lastSweep) < l.window {
		return
	}
	for key, entry := range l.attempts {
		if !now.Before(entry.resetAt) {
			delete(l.attempts, key)
		}
	}
	l.lastSweep = now
}

// Len reports the number of tracked keys. It is used by tests.
func (l *RateLimiter) Len() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.attempts)
}

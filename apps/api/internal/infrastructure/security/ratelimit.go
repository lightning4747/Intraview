package security

import (
	"sync"
	"time"
)

type bucket struct {
	tokens     float64
	lastRefill time.Time
	window     time.Duration
}

// InMemoryRateLimiter implements domain.RateLimiter using per-key token buckets.
type InMemoryRateLimiter struct {
	mu      sync.Mutex
	buckets map[string]*bucket
	now     func() time.Time
	ops     int
}

// NewInMemoryRateLimiter creates a thread-safe in-memory token-bucket rate limiter.
func NewInMemoryRateLimiter() *InMemoryRateLimiter {
	return NewInMemoryRateLimiterWithClock(time.Now)
}

// NewInMemoryRateLimiterWithClock creates a rate limiter with a custom clock for testing.
func NewInMemoryRateLimiterWithClock(now func() time.Time) *InMemoryRateLimiter {
	if now == nil {
		now = time.Now
	}
	return &InMemoryRateLimiter{
		buckets: make(map[string]*bucket),
		now:     now,
	}
}

// Allow consumes one token from key's bucket if available, refilling at limit/window.
func (l *InMemoryRateLimiter) Allow(key string, limit int, window time.Duration) bool {
	if key == "" || limit <= 0 || window <= 0 {
		return false
	}

	now := l.now()
	rate := float64(limit) / window.Seconds()

	l.mu.Lock()
	defer l.mu.Unlock()

	l.ops++
	if l.ops%1024 == 0 {
		l.pruneExpiredLocked(now)
	}

	b, ok := l.buckets[key]
	if !ok {
		l.buckets[key] = &bucket{
			tokens:     float64(limit) - 1,
			lastRefill: now,
			window:     window,
		}
		return true
	}

	elapsed := now.Sub(b.lastRefill).Seconds()
	if elapsed > 0 {
		b.tokens += elapsed * rate
		if b.tokens > float64(limit) {
			b.tokens = float64(limit)
		}
		b.lastRefill = now
	}
	b.window = window

	if b.tokens < 1.0 {
		return false
	}
	b.tokens -= 1.0
	return true
}

func (l *InMemoryRateLimiter) pruneExpiredLocked(now time.Time) {
	for k, b := range l.buckets {
		if now.Sub(b.lastRefill) > 2*b.window {
			delete(l.buckets, k)
		}
	}
}

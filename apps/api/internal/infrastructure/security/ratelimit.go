package security

import (
	"sync"
	"time"
)

const defaultMaxRateLimiterEntries = 10000

type bucket struct {
	tokens     float64
	lastRefill time.Time
	window     time.Duration
}

// InMemoryRateLimiter implements domain.RateLimiter using per-key token buckets.
type InMemoryRateLimiter struct {
	mu         sync.Mutex
	buckets    map[string]*bucket
	now        func() time.Time
	maxEntries int
	ops        int
}

// NewInMemoryRateLimiter creates a thread-safe in-memory token-bucket rate limiter.
func NewInMemoryRateLimiter() *InMemoryRateLimiter {
	return NewInMemoryRateLimiterWithClock(time.Now)
}

// NewInMemoryRateLimiterWithClock creates a rate limiter with a custom clock for testing.
func NewInMemoryRateLimiterWithClock(now func() time.Time) *InMemoryRateLimiter {
	return NewInMemoryRateLimiterWithMaxEntries(now, defaultMaxRateLimiterEntries)
}

// NewInMemoryRateLimiterWithMaxEntries creates a bounded rate limiter with a custom clock and entry cap.
func NewInMemoryRateLimiterWithMaxEntries(now func() time.Time, maxEntries int) *InMemoryRateLimiter {
	if now == nil {
		now = time.Now
	}
	if maxEntries <= 0 {
		maxEntries = defaultMaxRateLimiterEntries
	}
	return &InMemoryRateLimiter{
		buckets:    make(map[string]*bucket),
		now:        now,
		maxEntries: maxEntries,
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
		if len(l.buckets) >= l.maxEntries {
			l.pruneExpiredLocked(now)
			for len(l.buckets) >= l.maxEntries {
				l.evictOldestLocked()
			}
		}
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

func (l *InMemoryRateLimiter) evictOldestLocked() {
	var oldestKey string
	var oldestTime time.Time
	first := true
	for k, b := range l.buckets {
		if first || b.lastRefill.Before(oldestTime) {
			oldestKey = k
			oldestTime = b.lastRefill
			first = false
		}
	}
	if !first {
		delete(l.buckets, oldestKey)
	}
}

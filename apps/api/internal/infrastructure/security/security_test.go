package security_test

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/bow/intraview/apps/api/internal/domain"
	"github.com/bow/intraview/apps/api/internal/infrastructure/security"
)

func TestArgon2Hasher_HashAndVerify(t *testing.T) {
	t.Parallel()

	hasher := security.NewArgon2Hasher(2)
	ctx := context.Background()

	hash, err := hasher.Hash(ctx, "correct-horse-battery-staple")
	require.NoError(t, err)
	require.Contains(t, hash, "$argon2id$v=19$m=65536,t=1,p=4$")

	ok, err := hasher.Verify(ctx, "correct-horse-battery-staple", hash)
	require.NoError(t, err)
	require.True(t, ok)

	ok, err = hasher.Verify(ctx, "wrong-password", hash)
	require.NoError(t, err)
	require.False(t, ok)

	ok, err = hasher.Verify(ctx, "anything", "not-a-valid-phc-hash")
	require.NoError(t, err)
	require.False(t, ok)
}

func TestArgon2Hasher_SemaphoreSaturationReturnsTooManyRequests(t *testing.T) {
	t.Parallel()

	hasher := security.NewArgon2Hasher(2)

	// Hold both semaphore slots using goroutines that hash simultaneously, or
	// verify that when 2 operations are in flight a 3rd fails with ErrTooManyRequests.
	const total = 12
	results := make(chan error, total)
	var wg sync.WaitGroup
	start := make(chan struct{})

	for i := 0; i < total; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, err := hasher.Hash(context.Background(), "saturation-password-123")
			results <- err
		}()
	}
	close(start)
	wg.Wait()
	close(results)

	var successes, tooMany int
	for err := range results {
		if err == nil {
			successes++
		} else if errors.Is(err, domain.ErrTooManyRequests) {
			tooMany++
		} else {
			t.Fatalf("unexpected error: %v", err)
		}
	}

	require.GreaterOrEqual(t, successes, 1)
	require.GreaterOrEqual(t, tooMany, 1)
}

func TestArgon2Hasher_CanceledContextReturnsTooManyRequests(t *testing.T) {
	t.Parallel()

	hasher := security.NewArgon2Hasher(2)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := hasher.Hash(ctx, "password-123456")
	require.ErrorIs(t, err, domain.ErrTooManyRequests)

	_, err = hasher.Verify(ctx, "password-123456", "$argon2id$v=19$m=65536,t=1,p=4$c2FsdA$aGFzaA")
	require.ErrorIs(t, err, domain.ErrTooManyRequests)
}

func TestInMemoryRateLimiter(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	var mu sync.Mutex
	clock := func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return now
	}
	advance := func(d time.Duration) {
		mu.Lock()
		defer mu.Unlock()
		now = now.Add(d)
	}

	limiter := security.NewInMemoryRateLimiterWithClock(clock)

	// Limit 3 per hour.
	require.True(t, limiter.Allow("ip:1.2.3.4", 3, time.Hour))
	require.True(t, limiter.Allow("ip:1.2.3.4", 3, time.Hour))
	require.True(t, limiter.Allow("ip:1.2.3.4", 3, time.Hour))
	require.False(t, limiter.Allow("ip:1.2.3.4", 3, time.Hour))

	// Separate key has its own bucket.
	require.True(t, limiter.Allow("ip:5.6.7.8", 3, time.Hour))

	// Advance 20 minutes -> 1 token refilled (3/hour = 1 per 20 min).
	advance(20 * time.Minute)
	require.True(t, limiter.Allow("ip:1.2.3.4", 3, time.Hour))
	require.False(t, limiter.Allow("ip:1.2.3.4", 3, time.Hour))

	// Invalid inputs fail closed.
	require.False(t, limiter.Allow("", 3, time.Hour))
	require.False(t, limiter.Allow("ip:1.2.3.4", 0, time.Hour))
	require.False(t, limiter.Allow("ip:1.2.3.4", 3, 0))
}

func TestInMemoryRateLimiter_BoundedMaxEntriesEviction(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }

	limiter := security.NewInMemoryRateLimiterWithMaxEntries(clock, 3)

	// Exhaust k1 at t=0 so we can verify k1 is evicted when cap is reached.
	require.True(t, limiter.Allow("k1", 1, time.Minute))
	require.False(t, limiter.Allow("k1", 1, time.Minute))

	now = now.Add(10 * time.Second)
	require.True(t, limiter.Allow("k2", 1, time.Minute))

	now = now.Add(10 * time.Second)
	require.True(t, limiter.Allow("k3", 1, time.Minute))

	// Adding k4 must evict the oldest entry (k1).
	now = now.Add(10 * time.Second)
	require.True(t, limiter.Allow("k4", 1, time.Minute))

	// k1 was evicted, so calling Allow("k1", ...) creates a fresh bucket and succeeds.
	require.True(t, limiter.Allow("k1", 1, time.Minute))
}

func TestHMAC_SignAndVerify(t *testing.T) {
	t.Parallel()

	secret := "super-secret-hmac-key"
	now := time.Unix(1700000000, 0).UTC()
	body := []byte(`{"answer_count":2}`)

	sig, err := security.SignRequest(secret, now.Unix(), "POST", "/internal/interviews/123/complete", body)
	require.NoError(t, err)

	// Valid request within window.
	err = security.VerifyRequest(secret, strconv.FormatInt(now.Unix(), 10), sig, "POST", "/internal/interviews/123/complete", body, now.Add(59*time.Second))
	require.NoError(t, err)

	// Outside 60s window (past & future).
	err = security.VerifyRequest(secret, strconv.FormatInt(now.Unix(), 10), sig, "POST", "/internal/interviews/123/complete", body, now.Add(61*time.Second))
	require.ErrorIs(t, err, security.ErrExpiredHMACTimestamp)

	err = security.VerifyRequest(secret, strconv.FormatInt(now.Unix(), 10), sig, "POST", "/internal/interviews/123/complete", body, now.Add(-61*time.Second))
	require.ErrorIs(t, err, security.ErrExpiredHMACTimestamp)

	// Tampered body, method, or path.
	err = security.VerifyRequest(secret, strconv.FormatInt(now.Unix(), 10), sig, "POST", "/internal/interviews/123/complete", []byte(`{"answer_count":9}`), now)
	require.ErrorIs(t, err, security.ErrInvalidHMACSignature)

	err = security.VerifyRequest(secret, strconv.FormatInt(now.Unix(), 10), sig, "GET", "/internal/interviews/123/complete", body, now)
	require.ErrorIs(t, err, security.ErrInvalidHMACSignature)

	err = security.VerifyRequest(secret, strconv.FormatInt(now.Unix(), 10), sig, "POST", "/internal/interviews/456/complete", body, now)
	require.ErrorIs(t, err, security.ErrInvalidHMACSignature)

	// Empty secret.
	_, err = security.SignRequest("", now.Unix(), "POST", "/x", body)
	require.ErrorIs(t, err, security.ErrMissingHMACSecret)

	err = security.VerifyRequest("", strconv.FormatInt(now.Unix(), 10), sig, "POST", "/x", body, now)
	require.ErrorIs(t, err, security.ErrMissingHMACSecret)
}

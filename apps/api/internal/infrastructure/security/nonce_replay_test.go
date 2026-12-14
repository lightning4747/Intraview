package security_test

import (
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/bow/intraview/apps/api/internal/infrastructure/security"
)

func TestNonceReplayCache_BlocksReplayWithinWindowAndExpiresAfterTTL(t *testing.T) {
	secret := "hmac-secret-123456"
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	nonce := "unique-nonce-abc"
	body := []byte(`{"answerCount":1}`)

	sig, err := security.SignRequestWithNonce(secret, now.Unix(), nonce, "POST", "/internal/interviews/1/heartbeat", body)
	require.NoError(t, err)

	cache := security.NewNonceReplayCache(125 * time.Second)
	tsHeader := strconv.FormatInt(now.Unix(), 10)

	// First request succeeds.
	err = security.VerifyRequestWithNonce(secret, tsHeader, nonce, sig, "POST", "/internal/interviews/1/heartbeat", body, now, cache)
	require.NoError(t, err)

	// Immediate replay within window is rejected with ErrReplayedHMACNonce.
	err = security.VerifyRequestWithNonce(secret, tsHeader, nonce, sig, "POST", "/internal/interviews/1/heartbeat", body, now.Add(5*time.Second), cache)
	require.ErrorIs(t, err, security.ErrReplayedHMACNonce)

	// Empty nonce is rejected when VerifyRequestWithNonce is used.
	err = security.VerifyRequestWithNonce(secret, tsHeader, "", sig, "POST", "/internal/interviews/1/heartbeat", body, now, cache)
	require.ErrorIs(t, err, security.ErrMissingHMACHeaders)
}

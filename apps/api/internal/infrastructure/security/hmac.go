package security

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	HeaderTimestamp = "X-Intraview-Timestamp"
	HeaderNonce     = "X-Intraview-Nonce"
	HeaderSignature = "X-Intraview-Signature"

	// MaxHMACSkewSeconds is the maximum allowed clock skew for signed internal requests.
	MaxHMACSkewSeconds int64 = 60

	maxReplayCacheEntries = 10000
)

var (
	ErrMissingHMACSecret    = errors.New("hmac secret is required")
	ErrMissingHMACHeaders   = errors.New("missing hmac authentication headers")
	ErrInvalidHMACTimestamp = errors.New("invalid hmac timestamp")
	ErrExpiredHMACTimestamp = errors.New("hmac timestamp outside allowed window")
	ErrInvalidHMACSignature = errors.New("invalid hmac signature")
	ErrReplayedHMACNonce    = errors.New("hmac nonce already used")
)

// NonceReplayCache tracks recently seen HMAC nonces to prevent replay within the skew window.
type NonceReplayCache struct {
	mu      sync.Mutex
	entries map[string]time.Time
	ttl     time.Duration
}

// NewNonceReplayCache constructs a bounded replay cache with the given TTL.
func NewNonceReplayCache(ttl time.Duration) *NonceReplayCache {
	if ttl <= 0 {
		ttl = time.Duration(MaxHMACSkewSeconds*2+5) * time.Second
	}
	return &NonceReplayCache{
		entries: make(map[string]time.Time),
		ttl:     ttl,
	}
}

// CheckAndMark returns false if nonce was already seen and not expired; otherwise records it and returns true.
func (c *NonceReplayCache) CheckAndMark(nonce string, now time.Time) bool {
	c.mu.Lock()
	defer c.mu.Unlock()

	for k, exp := range c.entries {
		if !exp.After(now) {
			delete(c.entries, k)
		}
	}
	if _, exists := c.entries[nonce]; exists {
		return false
	}
	if len(c.entries) >= maxReplayCacheEntries {
		// Evict one arbitrary expired/oldest entry to keep memory bounded.
		for k := range c.entries {
			delete(c.entries, k)
			break
		}
	}
	c.entries[nonce] = now.Add(c.ttl)
	return true
}

func computeBodySHA256Hex(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

func buildCanonicalPayload(ts int64, nonce, method, path string, body []byte) string {
	if nonce != "" {
		return fmt.Sprintf("%d.%s.%s.%s.%s", ts, nonce, strings.ToUpper(method), path, computeBodySHA256Hex(body))
	}
	return fmt.Sprintf("%d.%s.%s.%s", ts, strings.ToUpper(method), path, computeBodySHA256Hex(body))
}

// SignRequest computes hex(HMAC-SHA256(secret, "{ts}.{method}.{path}.{sha256_hex(body)}")).
func SignRequest(secret string, ts int64, method, path string, body []byte) (string, error) {
	return SignRequestWithNonce(secret, ts, "", method, path, body)
}

// SignRequestWithNonce computes hex(HMAC-SHA256(secret, "{ts}.{nonce}.{method}.{path}.{sha256_hex(body)}")).
func SignRequestWithNonce(secret string, ts int64, nonce, method, path string, body []byte) (string, error) {
	if secret == "" {
		return "", ErrMissingHMACSecret
	}
	payload := buildCanonicalPayload(ts, nonce, method, path, body)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(payload))
	return hex.EncodeToString(mac.Sum(nil)), nil
}

// VerifyRequest validates the timestamp (within +-60s of now) and constant-time HMAC signature.
func VerifyRequest(secret, tsHeader, sigHeader, method, path string, body []byte, now time.Time) error {
	return verifyRequestInternal(secret, tsHeader, "", sigHeader, method, path, body, now, nil, false)
}

// VerifyRequestWithNonce validates timestamp, required X-Intraview-Nonce, signature, and replay cache.
func VerifyRequestWithNonce(secret, tsHeader, nonceHeader, sigHeader, method, path string, body []byte, now time.Time, cache *NonceReplayCache) error {
	return verifyRequestInternal(secret, tsHeader, nonceHeader, sigHeader, method, path, body, now, cache, true)
}

func verifyRequestInternal(secret, tsHeader, nonceHeader, sigHeader, method, path string, body []byte, now time.Time, cache *NonceReplayCache, requireNonce bool) error {
	if secret == "" {
		return ErrMissingHMACSecret
	}
	if tsHeader == "" || sigHeader == "" {
		return ErrMissingHMACHeaders
	}
	nonce := strings.TrimSpace(nonceHeader)
	if requireNonce && (nonce == "" || len(nonce) > 128) {
		return ErrMissingHMACHeaders
	}

	ts, err := strconv.ParseInt(strings.TrimSpace(tsHeader), 10, 64)
	if err != nil {
		return ErrInvalidHMACTimestamp
	}

	diff := now.Unix() - ts
	if diff < 0 {
		diff = -diff
	}
	if diff > MaxHMACSkewSeconds {
		return ErrExpiredHMACTimestamp
	}

	providedSig, err := hex.DecodeString(strings.TrimSpace(sigHeader))
	if err != nil {
		return ErrInvalidHMACSignature
	}

	expectedHex, err := SignRequestWithNonce(secret, ts, nonce, method, path, body)
	if err != nil {
		return err
	}
	expectedSig, err := hex.DecodeString(expectedHex)
	if err != nil {
		return err
	}

	if !hmac.Equal(providedSig, expectedSig) {
		return ErrInvalidHMACSignature
	}
	if cache != nil && nonce != "" && !cache.CheckAndMark(nonce, now) {
		return ErrReplayedHMACNonce
	}
	return nil
}

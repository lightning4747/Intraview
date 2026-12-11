package security

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

const (
	HeaderTimestamp = "X-Intraview-Timestamp"
	HeaderSignature = "X-Intraview-Signature"

	// MaxHMACSkewSeconds is the maximum allowed clock skew for signed internal requests.
	MaxHMACSkewSeconds int64 = 60
)

var (
	ErrMissingHMACSecret    = errors.New("hmac secret is required")
	ErrMissingHMACHeaders   = errors.New("missing hmac authentication headers")
	ErrInvalidHMACTimestamp = errors.New("invalid hmac timestamp")
	ErrExpiredHMACTimestamp = errors.New("hmac timestamp outside allowed window")
	ErrInvalidHMACSignature = errors.New("invalid hmac signature")
)

func computeBodySHA256Hex(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

func buildCanonicalPayload(ts int64, method, path string, body []byte) string {
	return fmt.Sprintf("%d.%s.%s.%s", ts, strings.ToUpper(method), path, computeBodySHA256Hex(body))
}

// SignRequest computes hex(HMAC-SHA256(secret, "{ts}.{method}.{path}.{sha256_hex(body)}")).
func SignRequest(secret string, ts int64, method, path string, body []byte) (string, error) {
	if secret == "" {
		return "", ErrMissingHMACSecret
	}
	payload := buildCanonicalPayload(ts, method, path, body)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(payload))
	return hex.EncodeToString(mac.Sum(nil)), nil
}

// VerifyRequest validates the timestamp (within +-60s of now) and constant-time HMAC signature.
func VerifyRequest(secret, tsHeader, sigHeader, method, path string, body []byte, now time.Time) error {
	if secret == "" {
		return ErrMissingHMACSecret
	}
	if tsHeader == "" || sigHeader == "" {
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

	expectedHex, err := SignRequest(secret, ts, method, path, body)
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
	return nil
}

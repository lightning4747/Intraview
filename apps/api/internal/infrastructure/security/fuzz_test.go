package security_test

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/bow/intraview/apps/api/internal/infrastructure/security"
)

func FuzzVerifyRequest(f *testing.F) {
	now := time.Unix(1734000000, 0).UTC()
	f.Add("secret-key", "1734000000", "nonce-1", "deadbeef", "POST", "/internal/parse", []byte(`{"ok":true}`))
	f.Add("", "", "", "", "GET", "/", []byte{})
	f.Add("secret-key", "not-an-int", "n", "zz", "POST", "/internal/x", []byte("body"))

	f.Fuzz(func(t *testing.T, secret, tsHeader, nonce, sigHeader, method, path string, body []byte) {
		_ = security.VerifyRequest(secret, tsHeader, sigHeader, method, path, body, now)
		_ = security.VerifyRequestWithNonce(secret, tsHeader, nonce, sigHeader, method, path, body, now, nil)

		trimmedNonce := strings.TrimSpace(nonce)
		if secret != "" && trimmedNonce != "" && len(trimmedNonce) <= 128 && method != "" {
			sig, err := security.SignRequestWithNonce(secret, now.Unix(), trimmedNonce, method, path, body)
			if err != nil {
				t.Fatalf("SignRequestWithNonce failed: %v", err)
			}
			cache := security.NewNonceReplayCache(2 * time.Minute)
			if err := security.VerifyRequestWithNonce(secret, strconv.FormatInt(now.Unix(), 10), trimmedNonce, sig, method, path, body, now, cache); err != nil {
				t.Fatalf("valid signed request rejected: %v", err)
			}
			// Replaying identical nonce must always fail.
			if err := security.VerifyRequestWithNonce(secret, strconv.FormatInt(now.Unix(), 10), trimmedNonce, sig, method, path, body, now, cache); err == nil {
				t.Fatal("expected replay with same nonce to fail")
			}
		}
	})
}

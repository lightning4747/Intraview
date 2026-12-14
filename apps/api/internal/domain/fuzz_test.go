package domain_test

import (
	"strings"
	"testing"

	"github.com/bow/intraview/apps/api/internal/domain"
)

func FuzzNormalizeEmail(f *testing.F) {
	f.Add("User.Name+alias@Gmail.COM")
	f.Add("  candidate+1@example.com ")
	f.Add("invalid-email")
	f.Add("@domain.com")
	f.Add("a@b")

	f.Fuzz(func(t *testing.T, raw string) {
		norm, err := domain.NormalizeEmail(raw)
		if err != nil {
			return
		}
		if norm != strings.ToLower(norm) {
			t.Fatalf("normalized email not lowercase: %q", norm)
		}
		// Normalization must be idempotent.
		norm2, err2 := domain.NormalizeEmail(norm)
		if err2 != nil || norm2 != norm {
			t.Fatalf("NormalizeEmail not idempotent: %q -> %q (%v)", norm, norm2, err2)
		}
	})
}

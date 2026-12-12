package domain

import (
	"fmt"
	"net/mail"
	"strings"
)

// NormalizeEmail canonicalizes an email address for signup, login, and rate limiting.
// It trims whitespace, folds to lowercase, rejects display names or non-bare addresses,
// strips + aliases across all domains, and strips dots from Gmail/Googlemail local parts.
func NormalizeEmail(raw string) (string, error) {
	trimmed := strings.ToLower(strings.TrimSpace(raw))
	addr, err := mail.ParseAddress(trimmed)
	if err != nil || addr.Address != trimmed {
		return "", fmt.Errorf("%w: invalid email address", ErrValidation)
	}

	local, domainPart, ok := strings.Cut(trimmed, "@")
	if !ok || local == "" || domainPart == "" {
		return "", fmt.Errorf("%w: invalid email address", ErrValidation)
	}

	if idx := strings.IndexByte(local, '+'); idx >= 0 {
		local = local[:idx]
	}

	if domainPart == "gmail.com" || domainPart == "googlemail.com" {
		local = strings.ReplaceAll(local, ".", "")
	}

	if local == "" {
		return "", fmt.Errorf("%w: invalid email address", ErrValidation)
	}

	normalized := local + "@" + domainPart
	addr2, err := mail.ParseAddress(normalized)
	if err != nil || addr2.Address != normalized {
		return "", fmt.Errorf("%w: invalid email address", ErrValidation)
	}

	return normalized, nil
}

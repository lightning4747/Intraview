package domain

import "strings"

var disposableDomains = map[string]struct{}{
	"10minutemail.com":  {},
	"guerrillamail.com": {},
	"mailinator.com":    {},
	"tempmail.com":      {},
	"throwawaymail.com": {},
	"yopmail.com":       {},
	"trashmail.com":     {},
	"sharklasers.com":   {},
	"getnada.com":       {},
	"dispostable.com":   {},
	"maildrop.cc":       {},
	"mohmal.com":        {},
	"temp-mail.org":     {},
	"fakeinbox.com":     {},
	"mintemail.com":     {},
}

func IsDisposableEmail(email string) bool {
	at := strings.LastIndexByte(email, '@')
	if at < 0 || at == len(email)-1 {
		return false
	}
	domainPart := strings.ToLower(strings.TrimSpace(email[at+1:]))
	_, blocked := disposableDomains[domainPart]
	return blocked
}

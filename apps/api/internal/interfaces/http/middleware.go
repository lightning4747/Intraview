package http

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/bow/intraview/apps/api/internal/application"
	"github.com/bow/intraview/apps/api/internal/domain"
	"github.com/bow/intraview/apps/api/internal/infrastructure/security"
)

const (
	SessionCookieName = "intraview_session"
	HeaderProxySecret = "X-Proxy-Secret"
	HeaderCFIP        = "CF-Connecting-IP"
	HeaderXFF         = "X-Forwarded-For"
)

type ctxKey int

const (
	ctxKeyUser ctxKey = iota
	ctxKeyClientIP
	ctxKeyTraceparent
)

func withUser(ctx context.Context, u domain.User) context.Context {
	return context.WithValue(ctx, ctxKeyUser, u)
}

func userFromContext(ctx context.Context) (domain.User, bool) {
	u, ok := ctx.Value(ctxKeyUser).(domain.User)
	return u, ok
}

func withClientIP(ctx context.Context, ip string) context.Context {
	return context.WithValue(ctx, ctxKeyClientIP, ip)
}

func clientIPFromContext(ctx context.Context) string {
	ip, _ := ctx.Value(ctxKeyClientIP).(string)
	return ip
}

func withTraceparent(ctx context.Context, tp string) context.Context {
	return context.WithValue(ctx, ctxKeyTraceparent, tp)
}

func traceparentFromContext(ctx context.Context) string {
	tp, _ := ctx.Value(ctxKeyTraceparent).(string)
	return tp
}

func writeJSONError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"status": status,
		"title":  http.StatusText(status),
		"detail": msg,
	})
}

func buildCSP(livekitHost string) string {
	host := strings.TrimSpace(livekitHost)
	host = strings.TrimPrefix(host, "https://")
	host = strings.TrimPrefix(host, "http://")
	host = strings.TrimPrefix(host, "wss://")
	host = strings.TrimPrefix(host, "ws://")
	host = strings.TrimSuffix(host, "/")

	connectSrc := "'self'"
	if host != "" {
		connectSrc = fmt.Sprintf("'self' wss://%s https://%s", host, host)
	}
	connectSrc += " https://challenges.cloudflare.com"

	return fmt.Sprintf(
		"default-src 'self'; connect-src %s; script-src 'self' https://challenges.cloudflare.com; frame-src https://challenges.cloudflare.com; object-src 'none'; frame-ancestors 'none'",
		connectSrc,
	)
}

// SecurityHeaders attaches CSP, nosniff, Referrer-Policy, and optional HSTS headers.
func SecurityHeaders(livekitHost string, enableHSTS bool, next http.Handler) http.Handler {
	csp := buildCSP(livekitHost)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", csp)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		if enableHSTS {
			h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		next.ServeHTTP(w, r)
	})
}

// TrustedClientIP extracts the client IP from CF-Connecting-IP or X-Forwarded-For
// only when X-Proxy-Secret matches proxySharedSecret in constant time.
func TrustedClientIP(r *http.Request, proxySharedSecret string) string {
	if proxySharedSecret != "" {
		provided := r.Header.Get(HeaderProxySecret)
		if subtle.ConstantTimeCompare([]byte(provided), []byte(proxySharedSecret)) == 1 {
			if cfIP := strings.TrimSpace(r.Header.Get(HeaderCFIP)); cfIP != "" {
				if parsed := net.ParseIP(cfIP); parsed != nil {
					return parsed.String()
				}
			}
			if xff := r.Header.Get(HeaderXFF); xff != "" {
				first, _, _ := strings.Cut(xff, ",")
				first = strings.TrimSpace(first)
				if parsed := net.ParseIP(first); parsed != nil {
					return parsed.String()
				}
			}
		}
	}

	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err == nil && host != "" {
		return host
	}
	return strings.TrimSpace(r.RemoteAddr)
}

// ProxySecretMiddleware rejects direct-to-origin /api/v1/* requests when
// proxySharedSecret is non-empty and X-Proxy-Secret does not match in constant time.
// /healthz, /readyz, /webhooks/livekit, and /internal/* remain exempt.
func ProxySecretMiddleware(proxySharedSecret string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if proxySharedSecret != "" && strings.HasPrefix(r.URL.Path, "/api/v1/") {
			provided := r.Header.Get(HeaderProxySecret)
			if subtle.ConstantTimeCompare([]byte(provided), []byte(proxySharedSecret)) != 1 {
				writeJSONError(w, http.StatusForbidden, "forbidden")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// ClientIPMiddleware resolves TrustedClientIP and traceparent into the request context.
func ClientIPMiddleware(proxySharedSecret string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := withClientIP(r.Context(), TrustedClientIP(r, proxySharedSecret))
		if tp := strings.TrimSpace(r.Header.Get("traceparent")); tp != "" {
			ctx = withTraceparent(ctx, tp)
		}
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func isMutatingMethod(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	default:
		return false
	}
}

func normalizeOrigin(origin string) string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(origin)), "/")
}

// CSRFOriginCheck enforces a strict Origin allowlist on mutating /api/v1/* routes.
// /webhooks/livekit and /internal/* are exempt.
func CSRFOriginCheck(allowedOrigins []string, next http.Handler) http.Handler {
	allowed := make(map[string]struct{}, len(allowedOrigins))
	for _, o := range allowedOrigins {
		if norm := normalizeOrigin(o); norm != "" {
			allowed[norm] = struct{}{}
		}
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/v1/") && isMutatingMethod(r.Method) {
			origin := normalizeOrigin(r.Header.Get("Origin"))
			if _, ok := allowed[origin]; !ok || origin == "" {
				writeJSONError(w, http.StatusForbidden, "origin not allowed")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func isProtectedAPIRoute(path string) bool {
	if !strings.HasPrefix(path, "/api/v1/") {
		return false
	}
	switch path {
	case "/api/v1/auth/register", "/api/v1/auth/login", "/api/v1/auth/logout":
		return false
	default:
		return true
	}
}

// SessionAuthMiddleware enforces fail-closed session cookie authentication on
// protected /api/v1/* routes.
func SessionAuthMiddleware(auth *application.AuthService, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !isProtectedAPIRoute(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}
		if auth == nil {
			writeJSONError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		cookie, err := r.Cookie(SessionCookieName)
		if err != nil || strings.TrimSpace(cookie.Value) == "" {
			writeJSONError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		user, err := auth.AuthenticateSession(r.Context(), cookie.Value)
		if err != nil {
			writeJSONError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		next.ServeHTTP(w, r.WithContext(withUser(r.Context(), user)))
	})
}

// HMACAuthMiddleware verifies X-Intraview-Timestamp and X-Intraview-Signature
// on /internal/* worker callbacks.
func HMACAuthMiddleware(secret string, nowFn func() time.Time, next http.Handler) http.Handler {
	if nowFn == nil {
		nowFn = time.Now
	}
	const maxInternalBodyBytes = 2 << 20 // 2 MiB
	replayCache := security.NewNonceReplayCache(time.Duration(security.MaxHMACSkewSeconds*2+5) * time.Second)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/internal/") {
			next.ServeHTTP(w, r)
			return
		}

		r.Body = http.MaxBytesReader(w, r.Body, maxInternalBodyBytes)
		body, err := io.ReadAll(r.Body)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, "failed to read request body")
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))

		err = security.VerifyRequestWithNonce(
			secret,
			r.Header.Get(security.HeaderTimestamp),
			r.Header.Get(security.HeaderNonce),
			r.Header.Get(security.HeaderSignature),
			r.Method,
			r.URL.Path,
			body,
			nowFn(),
			replayCache,
		)
		if err != nil {
			writeJSONError(w, http.StatusUnauthorized, "invalid hmac signature")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// MaxResumeBodyMiddleware enforces http.MaxBytesReader on POST /api/v1/resumes.
func MaxResumeBodyMiddleware(maxResumeBytes int64, next http.Handler) http.Handler {
	if maxResumeBytes <= 0 {
		maxResumeBytes = 5 << 20 // 5 MiB
	}
	// Allow 64 KiB overhead for multipart form boundary and part headers.
	const multipartOverhead = 64 << 10
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/api/v1/resumes" {
			r.Body = http.MaxBytesReader(w, r.Body, maxResumeBytes+multipartOverhead)
		}
		next.ServeHTTP(w, r)
	})
}

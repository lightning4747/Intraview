package http_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/bow/intraview/apps/api/internal/application"
	"github.com/bow/intraview/apps/api/internal/domain"
	"github.com/bow/intraview/apps/api/internal/infrastructure/security"
	httpiface "github.com/bow/intraview/apps/api/internal/interfaces/http"
)

type stubStore struct {
	domain.Store
	getSessionFn    func(ctx context.Context, tokenHash []byte) (domain.Session, domain.User, error)
	markLiveFn      func(ctx context.Context, interviewID string) (domain.Interview, bool, error)
	createSessionFn func(ctx context.Context, s domain.Session) error
}

func (s *stubStore) GetSessionWithUser(ctx context.Context, tokenHash []byte) (domain.Session, domain.User, error) {
	if s.getSessionFn != nil {
		return s.getSessionFn(ctx, tokenHash)
	}
	return domain.Session{}, domain.User{}, domain.ErrUnauthorized
}

func (s *stubStore) TouchSession(context.Context, []byte, time.Time, time.Time) error {
	return nil
}

func (s *stubStore) CreateSession(ctx context.Context, sess domain.Session) error {
	if s.createSessionFn != nil {
		return s.createSessionFn(ctx, sess)
	}
	return nil
}

func (s *stubStore) MarkInterviewLive(ctx context.Context, interviewID string) (domain.Interview, bool, error) {
	if s.markLiveFn != nil {
		return s.markLiveFn(ctx, interviewID)
	}
	return domain.Interview{ID: interviewID, Status: domain.InterviewLive}, true, nil
}

func (s *stubStore) WithinTx(ctx context.Context, fn func(tx domain.Tx) error) error {
	return fn(&stubTx{})
}

type stubTx struct {
	domain.Tx
}

func (t *stubTx) IncrementDailyUsageIfUnderCap(context.Context, string, int) (int, error) {
	return 1, nil
}

func (t *stubTx) CreateUser(_ context.Context, u domain.User) (domain.User, error) {
	u.CreatedAt = time.Now().UTC()
	return u, nil
}

func (t *stubTx) InsertCreditLedger(context.Context, string, *string, int, domain.LedgerKind, string, string) (bool, error) {
	return true, nil
}

type stubTurnstile struct {
	err error
}

func (t *stubTurnstile) Verify(context.Context, string, string) error {
	return t.err
}

type stubReadiness struct {
	err error
}

func (r *stubReadiness) CheckReady(context.Context) error {
	return r.err
}

type stubLKVerifier struct {
	evt httpiface.LiveKitWebhookEvent
	err error
}

func (v *stubLKVerifier) VerifyWebhook(*http.Request) (httpiface.LiveKitWebhookEvent, error) {
	return v.evt, v.err
}

func TestMapDomainError(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name   string
		err    error
		status int
	}{
		{"unauthorized", domain.ErrUnauthorized, http.StatusUnauthorized},
		{"invalid_credentials", domain.ErrInvalidCredentials, http.StatusUnauthorized},
		{"insufficient_credits", domain.ErrInsufficientCredits, http.StatusPaymentRequired},
		{"not_found", domain.ErrNotFound, http.StatusNotFound},
		{"email_taken", domain.ErrEmailTaken, http.StatusConflict},
		{"invalid_transition", domain.ErrInvalidTransition, http.StatusConflict},
		{"idempotency_pending", domain.ErrIdempotencyPending, http.StatusConflict},
		{"idempotency_conflict", domain.ErrIdempotencyConflict, http.StatusUnprocessableEntity},
		{"validation", domain.ErrValidation, http.StatusBadRequest},
		{"disposable_email", domain.ErrDisposableEmail, http.StatusBadRequest},
		{"turnstile", domain.ErrTurnstileFailed, http.StatusBadRequest},
		{"too_many_requests", domain.ErrTooManyRequests, http.StatusTooManyRequests},
		{"rate_limited", domain.ErrRateLimited, http.StatusTooManyRequests},
		{"daily_cap", domain.ErrDailyCapReached, http.StatusTooManyRequests},
		{"kill_switch", domain.ErrKillSwitchActive, http.StatusServiceUnavailable},
		{"unknown_internal", errors.New("db password leaked"), http.StatusInternalServerError},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mapped := httpiface.MapDomainError(tc.err)
			require.Equal(t, tc.status, mapped.GetStatus())
			if tc.status == http.StatusInternalServerError {
				require.NotContains(t, mapped.Error(), "db password leaked")
			}
		})
	}
}

func TestSecurityHeaders(t *testing.T) {
	t.Parallel()

	handler, _ := httpiface.NewRouter(httpiface.Dependencies{
		Config: httpiface.Config{
			LiveKitHost:  "example.livekit.cloud",
			CookieSecure: true,
		},
	})

	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	csp := rec.Header().Get("Content-Security-Policy")
	require.Contains(t, csp, "wss://example.livekit.cloud")
	require.Contains(t, csp, "https://example.livekit.cloud")
	require.Contains(t, csp, "https://challenges.cloudflare.com")
	require.Contains(t, csp, "object-src 'none'")
	require.Contains(t, csp, "frame-ancestors 'none'")
	require.Equal(t, "nosniff", rec.Header().Get("X-Content-Type-Options"))
	require.Equal(t, "strict-origin-when-cross-origin", rec.Header().Get("Referrer-Policy"))
	require.Contains(t, rec.Header().Get("Strict-Transport-Security"), "max-age=31536000")
}

func TestTrustedClientIP(t *testing.T) {
	t.Parallel()

	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	req.RemoteAddr = "10.0.0.5:43210"
	req.Header.Set("CF-Connecting-IP", "203.0.113.10")
	req.Header.Set("X-Forwarded-For", "198.51.100.2, 10.0.0.1")

	// Without matching X-Proxy-Secret, forwarded headers must be ignored.
	require.Equal(t, "10.0.0.5", httpiface.TrustedClientIP(req, "shared-secret"))

	req.Header.Set("X-Proxy-Secret", "wrong-secret")
	require.Equal(t, "10.0.0.5", httpiface.TrustedClientIP(req, "shared-secret"))

	// With matching X-Proxy-Secret, CF-Connecting-IP is trusted.
	req.Header.Set("X-Proxy-Secret", "shared-secret")
	require.Equal(t, "203.0.113.10", httpiface.TrustedClientIP(req, "shared-secret"))

	// Without CF-Connecting-IP, first IP of X-Forwarded-For is used.
	req.Header.Del("CF-Connecting-IP")
	require.Equal(t, "198.51.100.2", httpiface.TrustedClientIP(req, "shared-secret"))
}

func TestCSRFOriginCheck(t *testing.T) {
	t.Parallel()

	handler, _ := httpiface.NewRouter(httpiface.Dependencies{
		Config: httpiface.Config{
			AllowedOrigins: []string{"https://app.intraview.dev"},
		},
		LiveKitWebhooks: &stubLKVerifier{evt: httpiface.LiveKitWebhookEvent{Event: "room_finished"}},
	})

	// Missing Origin on mutating /api/v1/* -> 403.
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	require.Equal(t, http.StatusForbidden, rec.Code)

	// Disallowed Origin -> 403.
	req = httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", nil)
	req.Header.Set("Origin", "https://evil.example")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	require.Equal(t, http.StatusForbidden, rec.Code)

	// Allowed Origin -> proceeds (200).
	req = httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", nil)
	req.Header.Set("Origin", "https://app.intraview.dev")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)

	// /webhooks/livekit is exempt from Origin CSRF check.
	req = httptest.NewRequest(http.MethodPost, "/webhooks/livekit", nil)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
}

func TestSessionAuthFailClosed(t *testing.T) {
	t.Parallel()

	store := &stubStore{}
	authSvc := application.NewAuthService(store, security.NewArgon2Hasher(2), &stubTurnstile{}, security.NewInMemoryRateLimiter(), application.DefaultConfig())

	handler, _ := httpiface.NewRouter(httpiface.Dependencies{
		Auth: authSvc,
	})

	// Missing cookie -> 401.
	req := httptest.NewRequest(http.MethodGet, "/api/v1/me", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	require.Equal(t, http.StatusUnauthorized, rec.Code)

	// DB error -> 401 (fail-closed).
	store.getSessionFn = func(context.Context, []byte) (domain.Session, domain.User, error) {
		return domain.Session{}, domain.User{}, errors.New("connection refused")
	}
	req = httptest.NewRequest(http.MethodGet, "/api/v1/me", nil)
	req.AddCookie(&http.Cookie{Name: httpiface.SessionCookieName, Value: "raw-token"})
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	require.Equal(t, http.StatusUnauthorized, rec.Code)

	// Valid session -> 200.
	store.getSessionFn = func(context.Context, []byte) (domain.Session, domain.User, error) {
		return domain.Session{
				UserID:     "user-1",
				ExpiresAt:  time.Now().UTC().Add(time.Hour),
				LastSeenAt: time.Now().UTC(),
			}, domain.User{
				ID:            "user-1",
				Email:         "user@example.com",
				CreditBalance: 5,
			}, nil
	}
	req = httptest.NewRequest(http.MethodGet, "/api/v1/me", nil)
	req.AddCookie(&http.Cookie{Name: httpiface.SessionCookieName, Value: "raw-token"})
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
}

func TestHMACAuthMiddleware(t *testing.T) {
	t.Parallel()

	now := time.Unix(1700000000, 0).UTC()
	secret := "worker-hmac-secret"
	store := &stubStore{}
	interviewSvc := application.NewInterviewService(store, nil, nil, nil, application.DefaultConfig())

	handler, _ := httpiface.NewRouter(httpiface.Dependencies{
		Interviews: interviewSvc,
		Config: httpiface.Config{
			InternalHMACSecret: secret,
			Now:                func() time.Time { return now },
		},
	})

	path := "/internal/interviews/iv-1/started"

	// Unsigned request -> 401.
	req := httptest.NewRequest(http.MethodPost, path, nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	require.Equal(t, http.StatusUnauthorized, rec.Code)

	// Signed request -> 200.
	sig, err := security.SignRequest(secret, now.Unix(), http.MethodPost, path, nil)
	require.NoError(t, err)
	req = httptest.NewRequest(http.MethodPost, path, nil)
	req.Header.Set(security.HeaderTimestamp, strconv.FormatInt(now.Unix(), 10))
	req.Header.Set(security.HeaderSignature, sig)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
}

func TestHealthzAndReadyz(t *testing.T) {
	t.Parallel()

	draining := false
	readiness := &stubReadiness{}

	handler, _ := httpiface.NewRouter(httpiface.Dependencies{
		Readiness:  readiness,
		IsDraining: func() bool { return draining },
	})

	// /healthz always 200.
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	require.Equal(t, http.StatusOK, rec.Code)

	// /readyz 200 when ready.
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	require.Equal(t, http.StatusOK, rec.Code)

	// /readyz 503 when draining.
	draining = true
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	require.Equal(t, http.StatusServiceUnavailable, rec.Code)

	// /readyz 503 when DB check fails.
	draining = false
	readiness.err = errors.New("db down")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	require.Equal(t, http.StatusServiceUnavailable, rec.Code)
}

func TestGenerateOpenAPI(t *testing.T) {
	t.Parallel()

	raw, err := httpiface.GenerateOpenAPI(httpiface.Dependencies{})
	require.NoError(t, err)

	var doc map[string]any
	require.NoError(t, json.Unmarshal(raw, &doc))

	paths, ok := doc["paths"].(map[string]any)
	require.True(t, ok)
	for _, p := range []string{
		"/healthz",
		"/readyz",
		"/api/v1/auth/register",
		"/api/v1/auth/login",
		"/api/v1/auth/logout",
		"/api/v1/me",
		"/api/v1/resumes",
		"/api/v1/resumes/{id}",
		"/api/v1/resumes/{id}/roast",
		"/api/v1/resumes/{id}/improve",
		"/api/v1/jobs/{id}",
		"/api/v1/interviews/warmup",
		"/api/v1/interviews",
		"/api/v1/interviews/{id}",
	} {
		require.Contains(t, paths, p)
	}
}

func TestRegister_Argon2SaturationReturns429(t *testing.T) {
	t.Parallel()

	store := &stubStore{}
	authSvc := application.NewAuthService(
		store,
		security.NewArgon2Hasher(2),
		&stubTurnstile{},
		security.NewInMemoryRateLimiter(),
		application.DefaultConfig(),
	)

	handler, _ := httpiface.NewRouter(httpiface.Dependencies{
		Auth: authSvc,
		Config: httpiface.Config{
			AllowedOrigins: []string{"https://app.intraview.dev"},
		},
	})

	const total = 10
	statuses := make(chan int, total)
	var wg sync.WaitGroup
	start := make(chan struct{})

	for i := 0; i < total; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start
			body := `{"email":"user` + strconv.Itoa(idx) + `@example.com","password":"very-strong-password","turnstileToken":"tok"}`
			req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", bytes.NewBufferString(body))
			req.RemoteAddr = "192.0.2." + strconv.Itoa(idx+1) + ":1234"
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Origin", "https://app.intraview.dev")
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			statuses <- rec.Code
		}(i)
	}
	close(start)
	wg.Wait()
	close(statuses)

	var created, tooMany int
	for code := range statuses {
		switch code {
		case http.StatusCreated:
			created++
		case http.StatusTooManyRequests:
			tooMany++
		default:
			t.Fatalf("unexpected status code: %d (expected 201 or 429)", code)
		}
	}

	require.GreaterOrEqual(t, created, 1)
	require.GreaterOrEqual(t, tooMany, 1)
	_ = strings.Builder{}
}

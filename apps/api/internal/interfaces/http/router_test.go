package http_test

import (
	"bytes"
	"context"
	"encoding/hex"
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

func (t *stubTx) GetUserByEmailIncludingDeletedForUpdate(context.Context, string) (domain.User, error) {
	return domain.User{}, domain.ErrNotFound
}

func (t *stubTx) CreateUser(_ context.Context, u domain.User) (domain.User, error) {
	u.CreatedAt = time.Now().UTC()
	return u, nil
}

func (t *stubTx) RestoreSoftDeletedUser(_ context.Context, userID, passwordHash string) (domain.User, error) {
	return domain.User{ID: userID, PasswordHash: passwordHash, CreditBalance: 0, CreatedAt: time.Now().UTC()}, nil
}

func (t *stubTx) DeleteUser(context.Context, string) error {
	return nil
}

func (t *stubTx) HardDeleteUser(context.Context, string) error {
	return nil
}

func (t *stubTx) InsertCreditLedger(context.Context, string, *string, int, domain.LedgerKind, string, string) (bool, error) {
	return true, nil
}

func (t *stubTx) EnqueueRoastOrImprove(context.Context, string, string, string, domain.ActionType, string) (int64, error) {
	return 1, nil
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

	// Signed request with nonce -> 200.
	nonce := "nonce-test-1"
	sig, err := security.SignRequestWithNonce(secret, now.Unix(), nonce, http.MethodPost, path, nil)
	require.NoError(t, err)
	req = httptest.NewRequest(http.MethodPost, path, nil)
	req.Header.Set(security.HeaderTimestamp, strconv.FormatInt(now.Unix(), 10))
	req.Header.Set(security.HeaderNonce, nonce)
	req.Header.Set(security.HeaderSignature, sig)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)

	// Replayed request with same nonce -> 401.
	reqReplay := httptest.NewRequest(http.MethodPost, path, nil)
	reqReplay.Header.Set(security.HeaderTimestamp, strconv.FormatInt(now.Unix(), 10))
	reqReplay.Header.Set(security.HeaderNonce, nonce)
	reqReplay.Header.Set(security.HeaderSignature, sig)
	recReplay := httptest.NewRecorder()
	handler.ServeHTTP(recReplay, reqReplay)
	require.Equal(t, http.StatusUnauthorized, recReplay.Code)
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

	rawStr := string(raw)
	require.NotContains(t, strings.ToLower(rawStr), "spice")
	require.NotContains(t, rawStr, `"mild"`)
	require.NotContains(t, rawStr, `"medium"`)
	require.NotContains(t, rawStr, `"extra"`)

	roastPath, ok := paths["/api/v1/resumes/{id}/roast"].(map[string]any)
	require.True(t, ok)
	roastPost, ok := roastPath["post"].(map[string]any)
	require.True(t, ok)
	require.NotContains(t, roastPost, "requestBody")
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
}

type statefulHTTPStore struct {
	mu          sync.Mutex
	users       map[string]domain.User
	sessions    map[string]domain.Session
	resumes     map[string]domain.Resume
	jobs        map[string]domain.Job
	idempotency map[string]domain.IdempotencyRecord
	ledger      map[string]bool
	daily       map[string]int
	riverSeq    int64
}

func newStatefulHTTPStore() *statefulHTTPStore {
	return &statefulHTTPStore{
		users:       make(map[string]domain.User),
		sessions:    make(map[string]domain.Session),
		resumes:     make(map[string]domain.Resume),
		jobs:        make(map[string]domain.Job),
		idempotency: make(map[string]domain.IdempotencyRecord),
		ledger:      make(map[string]bool),
		daily:       make(map[string]int),
	}
}

func (s *statefulHTTPStore) WithinTx(ctx context.Context, fn func(tx domain.Tx) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return fn(&statefulHTTPTx{s: s})
}

func (s *statefulHTTPStore) GetUserByEmail(_ context.Context, email string) (domain.User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, u := range s.users {
		if u.Email == email && u.DeletedAt == nil {
			return u, nil
		}
	}
	return domain.User{}, domain.ErrNotFound
}

func (s *statefulHTTPStore) GetUserByID(_ context.Context, userID string) (domain.User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.users[userID]
	if !ok || u.DeletedAt != nil {
		return domain.User{}, domain.ErrNotFound
	}
	return u, nil
}

func (s *statefulHTTPStore) DeleteUser(ctx context.Context, userID string) error {
	return s.WithinTx(ctx, func(tx domain.Tx) error {
		return tx.DeleteUser(ctx, userID)
	})
}

func (s *statefulHTTPStore) GetDailyUsage(_ context.Context, resource string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.daily[resource], nil
}

func (s *statefulHTTPStore) GetIdempotencyKey(_ context.Context, userID, key string) (domain.IdempotencyRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.idempotency[userID+":"+key]
	if !ok {
		return domain.IdempotencyRecord{}, domain.ErrNotFound
	}
	return rec, nil
}

func (s *statefulHTTPStore) CreateSession(_ context.Context, sess domain.Session) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sessions[hex.EncodeToString(sess.TokenHash)] = sess
	return nil
}

func (s *statefulHTTPStore) GetSessionWithUser(_ context.Context, tokenHash []byte) (domain.Session, domain.User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.sessions[hex.EncodeToString(tokenHash)]
	if !ok || !sess.ExpiresAt.After(time.Now().UTC()) {
		return domain.Session{}, domain.User{}, domain.ErrUnauthorized
	}
	u, ok := s.users[sess.UserID]
	if !ok || u.DeletedAt != nil {
		return domain.Session{}, domain.User{}, domain.ErrUnauthorized
	}
	return sess, u, nil
}

func (s *statefulHTTPStore) TouchSession(context.Context, []byte, time.Time, time.Time) error {
	return nil
}

func (s *statefulHTTPStore) DeleteSession(_ context.Context, tokenHash []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.sessions, hex.EncodeToString(tokenHash))
	return nil
}

func (s *statefulHTTPStore) CreateResume(_ context.Context, r domain.Resume) (domain.Resume, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.resumes[r.ID] = r
	return r, nil
}

func (s *statefulHTTPStore) GetResumeByID(_ context.Context, resumeID, userID string) (domain.Resume, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.resumes[resumeID]
	if !ok || r.UserID != userID {
		return domain.Resume{}, domain.ErrNotFound
	}
	return r, nil
}

func (s *statefulHTTPStore) ListResumesByUser(context.Context, string) ([]domain.Resume, error) {
	return nil, nil
}

func (s *statefulHTTPStore) GetJobByID(_ context.Context, jobID, userID string) (domain.Job, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	j, ok := s.jobs[jobID]
	if !ok || j.UserID != userID {
		return domain.Job{}, domain.ErrNotFound
	}
	return j, nil
}

func (s *statefulHTTPStore) GetInterviewByID(context.Context, string, string) (domain.Interview, error) {
	return domain.Interview{}, domain.ErrNotFound
}
func (s *statefulHTTPStore) GetInterviewByRoomName(context.Context, string) (domain.Interview, error) {
	return domain.Interview{}, domain.ErrNotFound
}
func (s *statefulHTTPStore) TransitionInterviewStatus(context.Context, string, domain.InterviewStatus, domain.InterviewStatus) (domain.Interview, bool, error) {
	return domain.Interview{}, false, nil
}
func (s *statefulHTTPStore) MarkInterviewLive(context.Context, string) (domain.Interview, bool, error) {
	return domain.Interview{}, false, nil
}
func (s *statefulHTTPStore) UpdateInterviewHeartbeat(context.Context, string, []byte, int, int) error {
	return nil
}
func (s *statefulHTTPStore) CompleteInterviewToFinalizing(context.Context, string, []byte, int, int) (domain.Interview, bool, error) {
	return domain.Interview{}, false, nil
}
func (s *statefulHTTPStore) MoveLiveToFinalizing(context.Context, string) (domain.Interview, bool, error) {
	return domain.Interview{}, false, nil
}

type statefulHTTPTx struct {
	domain.Tx
	s *statefulHTTPStore
}

func (t *statefulHTTPTx) IncrementDailyUsageIfUnderCap(_ context.Context, resource string, cap int) (int, error) {
	if t.s.daily[resource] >= cap {
		return 0, domain.ErrDailyCapReached
	}
	t.s.daily[resource]++
	return t.s.daily[resource], nil
}

func (t *statefulHTTPTx) GetUserByEmailIncludingDeletedForUpdate(_ context.Context, email string) (domain.User, error) {
	for _, u := range t.s.users {
		if u.Email == email {
			return u, nil
		}
	}
	return domain.User{}, domain.ErrNotFound
}

func (t *statefulHTTPTx) CreateUser(_ context.Context, u domain.User) (domain.User, error) {
	u.CreatedAt = time.Now().UTC()
	t.s.users[u.ID] = u
	return u, nil
}

func (t *statefulHTTPTx) RestoreSoftDeletedUser(_ context.Context, userID, passwordHash string) (domain.User, error) {
	u, ok := t.s.users[userID]
	if !ok || u.DeletedAt == nil {
		return domain.User{}, domain.ErrNotFound
	}
	u.DeletedAt = nil
	u.PasswordHash = passwordHash
	u.CreditBalance = 0
	t.s.users[userID] = u
	return u, nil
}

func (t *statefulHTTPTx) DeleteUser(_ context.Context, userID string) error {
	if u, ok := t.s.users[userID]; ok && u.DeletedAt == nil {
		now := time.Now().UTC()
		u.DeletedAt = &now
		u.CreditBalance = 0
		u.PasswordHash = ""
		t.s.users[userID] = u
	}
	for k, sess := range t.s.sessions {
		if sess.UserID == userID {
			delete(t.s.sessions, k)
		}
	}
	return nil
}

func (t *statefulHTTPTx) HardDeleteUser(_ context.Context, userID string) error {
	delete(t.s.users, userID)
	return nil
}

func (t *statefulHTTPTx) InsertCreditLedger(_ context.Context, _ string, _ *string, _ int, kind domain.LedgerKind, referenceID, _ string) (bool, error) {
	k := referenceID + ":" + string(kind)
	if t.s.ledger[k] {
		return false, nil
	}
	t.s.ledger[k] = true
	return true, nil
}

func (t *statefulHTTPTx) DebitUserCredits(_ context.Context, userID string, cost int) (int, error) {
	u, ok := t.s.users[userID]
	if !ok || u.DeletedAt != nil || u.CreditBalance < cost {
		return 0, domain.ErrInsufficientCredits
	}
	u.CreditBalance -= cost
	t.s.users[userID] = u
	return u.CreditBalance, nil
}

func (t *statefulHTTPTx) TryInsertIdempotencyKey(_ context.Context, userID, key, requestHash string) (bool, domain.IdempotencyRecord, error) {
	k := userID + ":" + key
	if rec, ok := t.s.idempotency[k]; ok {
		return false, rec, nil
	}
	rec := domain.IdempotencyRecord{UserID: userID, Key: key, RequestHash: requestHash}
	t.s.idempotency[k] = rec
	return true, rec, nil
}

func (t *statefulHTTPTx) CompleteIdempotencyKey(_ context.Context, userID, key string, status int, body []byte) error {
	k := userID + ":" + key
	rec := t.s.idempotency[k]
	rec.ResponseStatus = &status
	rec.ResponseBody = body
	t.s.idempotency[k] = rec
	return nil
}

func (t *statefulHTTPTx) EnqueueRoastOrImprove(context.Context, string, string, string, domain.ActionType, string) (int64, error) {
	t.s.riverSeq++
	return t.s.riverSeq, nil
}

func (t *statefulHTTPTx) CreateJob(_ context.Context, job domain.Job) (domain.Job, error) {
	t.s.jobs[job.ID] = job
	return job, nil
}

func TestPostRoastAcceptsEmptyOrEmptyObjectBody(t *testing.T) {
	t.Parallel()

	store := newStatefulHTTPStore()
	store.users["user-1"] = domain.User{ID: "user-1", Email: "user@example.com", CreditBalance: 5}
	store.resumes["res-1"] = domain.Resume{ID: "res-1", UserID: "user-1", Title: "cv.pdf"}

	rawTok := "valid-roast-token"
	require.NoError(t, store.CreateSession(context.Background(), domain.Session{
		TokenHash:  application.HashSessionToken(rawTok),
		UserID:     "user-1",
		ExpiresAt:  time.Now().UTC().Add(time.Hour),
		LastSeenAt: time.Now().UTC(),
	}))

	cfg := application.DefaultConfig()
	authSvc := application.NewAuthService(store, security.NewArgon2Hasher(2), &stubTurnstile{}, security.NewInMemoryRateLimiter(), cfg)
	jobSvc := application.NewJobService(store, cfg)

	handler, _ := httpiface.NewRouter(httpiface.Dependencies{
		Auth: authSvc,
		Jobs: jobSvc,
		Config: httpiface.Config{
			AllowedOrigins: []string{"https://app.intraview.dev"},
		},
	})

	// 1. Empty JSON object {}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/resumes/res-1/roast", bytes.NewBufferString(`{}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "https://app.intraview.dev")
	req.Header.Set("Idempotency-Key", "roast-empty-obj")
	req.AddCookie(&http.Cookie{Name: httpiface.SessionCookieName, Value: rawTok})
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	require.Equal(t, http.StatusAccepted, rec.Code)

	// 2. Completely empty body
	req = httptest.NewRequest(http.MethodPost, "/api/v1/resumes/res-1/roast", nil)
	req.Header.Set("Origin", "https://app.intraview.dev")
	req.Header.Set("Idempotency-Key", "roast-empty-body")
	req.AddCookie(&http.Cookie{Name: httpiface.SessionCookieName, Value: rawTok})
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	require.Equal(t, http.StatusAccepted, rec.Code)

	var body struct {
		JobID string `json:"jobId"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	require.NotEmpty(t, body.JobID)
}

func TestAuthHTTP_RegisterDeleteReregisterLoginNormalizedRoundtrip(t *testing.T) {
	t.Parallel()

	store := newStatefulHTTPStore()
	cfg := application.DefaultConfig()
	cfg.DailyCaps.Signups = 100
	authSvc := application.NewAuthService(store, security.NewArgon2Hasher(2), &stubTurnstile{}, security.NewInMemoryRateLimiter(), cfg)

	handler, _ := httpiface.NewRouter(httpiface.Dependencies{
		Auth: authSvc,
		Config: httpiface.Config{
			AllowedOrigins: []string{"https://app.intraview.dev"},
		},
	})

	// 1. Register with Gmail dots + +alias + mixed case -> normalized email & 5 credits.
	regBody := `{"email":"First.Last+promo@Gmail.com","password":"very-strong-password","turnstileToken":"tok"}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", bytes.NewBufferString(regBody))
	req.RemoteAddr = "198.51.100.10:1234"
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "https://app.intraview.dev")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	require.Equal(t, http.StatusCreated, rec.Code)

	var regResp struct {
		User httpiface.UserDTO `json:"user"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &regResp))
	require.Equal(t, "firstlast@gmail.com", regResp.User.Email)
	require.Equal(t, domain.StartingCredits, regResp.User.CreditBalance)
	cookies := rec.Result().Cookies()
	require.NotEmpty(t, cookies)
	sessionCookie := cookies[0]

	// 2. Delete account via DELETE /api/v1/me.
	req = httptest.NewRequest(http.MethodDelete, "/api/v1/me", nil)
	req.Header.Set("Origin", "https://app.intraview.dev")
	req.AddCookie(sessionCookie)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)

	// Old session is now unauthorized.
	req = httptest.NewRequest(http.MethodGet, "/api/v1/me", nil)
	req.AddCookie(sessionCookie)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	require.Equal(t, http.StatusUnauthorized, rec.Code)

	// 3. Re-register with an equivalent variant within 30 days -> 201 Created, restored with 0 credits.
	reRegBody := `{"email":"f.i.r.s.t.l.a.s.t+again@gmail.com","password":"new-strong-password","turnstileToken":"tok"}`
	req = httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", bytes.NewBufferString(reRegBody))
	req.RemoteAddr = "198.51.100.11:1234"
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "https://app.intraview.dev")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	require.Equal(t, http.StatusCreated, rec.Code)

	var reRegResp struct {
		User httpiface.UserDTO `json:"user"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &reRegResp))
	require.Equal(t, regResp.User.ID, reRegResp.User.ID)
	require.Equal(t, "firstlast@gmail.com", reRegResp.User.Email)
	require.Equal(t, 0, reRegResp.User.CreditBalance)

	// 4. Login with another equivalent variant succeeds and reports 0 credits.
	loginBody := `{"email":"FIRSTLAST+login@gmail.com","password":"new-strong-password","turnstileToken":"tok"}`
	req = httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewBufferString(loginBody))
	req.RemoteAddr = "198.51.100.12:1234"
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "https://app.intraview.dev")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)

	var loginResp struct {
		User httpiface.UserDTO `json:"user"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &loginResp))
	require.Equal(t, regResp.User.ID, loginResp.User.ID)
	require.Equal(t, 0, loginResp.User.CreditBalance)
}

func TestProxySecretMiddleware(t *testing.T) {
	t.Parallel()

	const secret = "edge-proxy-secret-value"
	handler, _ := httpiface.NewRouter(httpiface.Dependencies{
		Readiness:       &stubReadiness{},
		LiveKitWebhooks: &stubLKVerifier{evt: httpiface.LiveKitWebhookEvent{Event: "room_finished", RoomName: "room-1"}},
		Config: httpiface.Config{
			AllowedOrigins:     []string{"https://app.intraview.dev"},
			ProxySharedSecret:  secret,
			InternalHMACSecret: "internal-hmac-secret",
		},
	})

	// 1. /api/v1/* without X-Proxy-Secret is rejected with 403.
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewBufferString(`{}`))
	req.Header.Set("Origin", "https://app.intraview.dev")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	require.Equal(t, http.StatusForbidden, rec.Code)

	// 2. /api/v1/* with wrong X-Proxy-Secret is rejected with 403.
	req = httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewBufferString(`{}`))
	req.Header.Set("Origin", "https://app.intraview.dev")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(httpiface.HeaderProxySecret, "wrong-secret")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	require.Equal(t, http.StatusForbidden, rec.Code)

	// 3. /api/v1/* with valid X-Proxy-Secret passes ProxySecretMiddleware (reaches auth handler).
	req = httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewBufferString(`{"email":"a@b.com","password":"longpassword1","turnstileToken":"t"}`))
	req.Header.Set("Origin", "https://app.intraview.dev")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(httpiface.HeaderProxySecret, secret)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	require.NotEqual(t, http.StatusForbidden, rec.Code)

	// 4. Exempt routes (/healthz, /readyz, /webhooks/livekit, /internal/*) work without X-Proxy-Secret.
	for _, tc := range []struct {
		method string
		path   string
		want   int
	}{
		{http.MethodGet, "/healthz", http.StatusOK},
		{http.MethodGet, "/readyz", http.StatusOK},
		{http.MethodPost, "/webhooks/livekit", http.StatusOK},
		{http.MethodPost, "/internal/interviews/123/started", http.StatusUnauthorized}, // reaches HMAC middleware, not blocked by ProxySecret
	} {
		r := httptest.NewRequest(tc.method, tc.path, nil)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		require.Equal(t, tc.want, w.Code, "path=%s", tc.path)
	}
}

func TestMapDomainError_429IncludesRetryAfter(t *testing.T) {
	t.Parallel()

	for _, err := range []error{
		domain.ErrTooManyRequests,
		domain.ErrRateLimited,
		domain.ErrDailyCapReached,
	} {
		statusErr := httpiface.MapDomainError(err)
		require.Equal(t, http.StatusTooManyRequests, statusErr.GetStatus())
		headersErr, ok := statusErr.(interface{ GetHeaders() http.Header })
		require.True(t, ok, "expected huma.HeadersError for %v", err)
		require.Equal(t, "60", headersErr.GetHeaders().Get("Retry-After"))
	}
}

type denyAllLimiter struct{}

func (denyAllLimiter) Allow(string, int, time.Duration) bool { return false }

func TestPerUserRateLimiting_AuthenticatedMutatingEndpoints(t *testing.T) {
	t.Parallel()

	const sessionToken = "valid-session-token"
	store := &stubStore{
		getSessionFn: func(_ context.Context, _ []byte) (domain.Session, domain.User, error) {
			return domain.Session{UserID: "user-1", ExpiresAt: time.Now().Add(time.Hour)},
				domain.User{ID: "user-1", Email: "u@example.com", CreditBalance: 5},
				nil
		},
	}
	authSvc := application.NewAuthService(store, security.NewArgon2Hasher(2), &stubTurnstile{}, security.NewInMemoryRateLimiter(), application.DefaultConfig())

	handler, _ := httpiface.NewRouter(httpiface.Dependencies{
		Auth:        authSvc,
		RateLimiter: denyAllLimiter{},
		Config: httpiface.Config{
			AllowedOrigins: []string{"https://app.intraview.dev"},
		},
	})

	endpoints := []struct {
		method      string
		path        string
		contentType string
		body        string
		idemKey     string
	}{
		{http.MethodPost, "/api/v1/resumes", "multipart/form-data; boundary=xyz", "--xyz--\r\n", ""},
		{http.MethodPost, "/api/v1/resumes/res-1/roast", "application/json", `{}`, "k1"},
		{http.MethodPost, "/api/v1/resumes/res-1/improve", "application/json", `{}`, "k2"},
		{http.MethodPost, "/api/v1/interviews", "application/json", `{"resumeId":"res-1"}`, "k3"},
		{http.MethodDelete, "/api/v1/me", "", "", ""},
	}

	for _, ep := range endpoints {
		t.Run(ep.method+" "+ep.path, func(t *testing.T) {
			req := httptest.NewRequest(ep.method, ep.path, bytes.NewBufferString(ep.body))
			req.Header.Set("Origin", "https://app.intraview.dev")
			if ep.contentType != "" {
				req.Header.Set("Content-Type", ep.contentType)
			}
			if ep.idemKey != "" {
				req.Header.Set("Idempotency-Key", ep.idemKey)
			}
			req.AddCookie(&http.Cookie{Name: httpiface.SessionCookieName, Value: sessionToken})

			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			require.Equal(t, http.StatusTooManyRequests, rec.Code, "body=%s", rec.Body.String())
			require.Equal(t, "60", rec.Header().Get("Retry-After"))
		})
	}
}

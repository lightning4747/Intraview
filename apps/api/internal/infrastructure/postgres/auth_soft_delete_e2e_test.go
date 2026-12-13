package postgres_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/bow/intraview/apps/api/internal/application"
	"github.com/bow/intraview/apps/api/internal/domain"
	pgstore "github.com/bow/intraview/apps/api/internal/infrastructure/postgres"
	"github.com/bow/intraview/apps/api/internal/infrastructure/security"
	httpiface "github.com/bow/intraview/apps/api/internal/interfaces/http"
)

type noopTurnstileVerifier struct{}

func (noopTurnstileVerifier) Verify(context.Context, string, string) error {
	return nil
}

type authUserEnvelope struct {
	User httpiface.UserDTO `json:"user"`
}

func setupAuthRouterE2E(t *testing.T) (*pgxpool.Pool, *pgstore.Store, http.Handler) {
	t.Helper()
	pool, _ := setupTestPostgres(t)
	store := pgstore.NewStore(pool)

	cfg := application.DefaultConfig()
	cfg.DailyCaps.Signups = 100
	authSvc := application.NewAuthService(
		store,
		security.NewArgon2Hasher(2),
		noopTurnstileVerifier{},
		security.NewInMemoryRateLimiter(),
		cfg,
	)

	handler, _ := httpiface.NewRouter(httpiface.Dependencies{
		Auth: authSvc,
		Config: httpiface.Config{
			AllowedOrigins: []string{"https://app.intraview.dev"},
		},
	})
	return pool, store, handler
}

func execAuthHTTP(
	t *testing.T,
	handler http.Handler,
	method, path string,
	body any,
	remoteAddr string,
	cookie *http.Cookie,
) *httptest.ResponseRecorder {
	t.Helper()

	var buf bytes.Buffer
	if body != nil {
		require.NoError(t, json.NewEncoder(&buf).Encode(body))
	}
	req := httptest.NewRequest(method, path, &buf)
	req.RemoteAddr = remoteAddr
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if method != http.MethodGet && method != http.MethodHead {
		req.Header.Set("Origin", "https://app.intraview.dev")
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func findSessionCookie(t *testing.T, rec *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	for _, c := range rec.Result().Cookies() {
		if c.Name == httpiface.SessionCookieName {
			return c
		}
	}
	t.Fatalf("missing %s cookie in response", httpiface.SessionCookieName)
	return nil
}

func TestAuthSoftDelete_ImmediateReregisterNormalizedEmailKeepsZeroCredits(t *testing.T) {
	pool, store, handler := setupAuthRouterE2E(t)
	ctx := context.Background()

	const (
		remoteAddr  = "198.51.100.50:1234"
		normEmail   = "firstlast@gmail.com"
		password1   = "initial-strong-password-1"
		password2   = "second-strong-password-2"
		password3   = "third-strong-password-3"
	)

	// 1. Register with Gmail dot/plus/case variant -> 201 Created, 5 credits, normalized email, grant ledger row.
	rec := execAuthHTTP(t, handler, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email":          "First.Last+test@Gmail.com",
		"password":       password1,
		"turnstileToken": "tok",
	}, remoteAddr, nil)
	require.Equal(t, http.StatusCreated, rec.Code)

	var reg1 authUserEnvelope
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &reg1))
	require.NotEmpty(t, reg1.User.ID)
	require.Equal(t, normEmail, reg1.User.Email)
	require.Equal(t, domain.StartingCredits, reg1.User.CreditBalance)
	session1 := findSessionCookie(t, rec)
	require.NotEmpty(t, session1.Value)

	userUUID := uuid.MustParse(reg1.User.ID)

	var dbEmail, dbPasswordHash string
	var dbCredits int
	var dbDeletedAt *string
	err := pool.QueryRow(ctx,
		"SELECT email, credit_balance, password_hash, deleted_at::text FROM users WHERE id = $1",
		userUUID,
	).Scan(&dbEmail, &dbCredits, &dbPasswordHash, &dbDeletedAt)
	require.NoError(t, err)
	require.Equal(t, normEmail, dbEmail)
	require.Equal(t, domain.StartingCredits, dbCredits)
	require.NotEmpty(t, dbPasswordHash)
	require.Nil(t, dbDeletedAt)

	var grantCount int
	err = pool.QueryRow(ctx,
		"SELECT count(*) FROM credit_ledger WHERE user_id = $1 AND kind = 'grant' AND delta = $2",
		userUUID, domain.StartingCredits,
	).Scan(&grantCount)
	require.NoError(t, err)
	require.Equal(t, 1, grantCount)

	// 2. Debit credits and verify balance drops in DB and via GET /api/v1/me.
	err = store.WithinTx(ctx, func(tx domain.Tx) error {
		bal, debitErr := tx.DebitUserCredits(ctx, reg1.User.ID, 2)
		if debitErr != nil {
			return debitErr
		}
		require.Equal(t, 3, bal)
		return nil
	})
	require.NoError(t, err)

	rec = execAuthHTTP(t, handler, http.MethodGet, "/api/v1/me", nil, remoteAddr, session1)
	require.Equal(t, http.StatusOK, rec.Code)
	var me1 authUserEnvelope
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &me1))
	require.Equal(t, 3, me1.User.CreditBalance)

	// 3. DELETE /api/v1/me -> 200 OK, soft-deleted in DB, credits & password_hash wiped,
	// credit_ledger anonymized, and old session returns 401.
	rec = execAuthHTTP(t, handler, http.MethodDelete, "/api/v1/me", nil, remoteAddr, session1)
	require.Equal(t, http.StatusOK, rec.Code)

	var delBody struct {
		Deleted bool `json:"deleted"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &delBody))
	require.True(t, delBody.Deleted)

	err = pool.QueryRow(ctx,
		"SELECT credit_balance, password_hash, deleted_at::text FROM users WHERE id = $1",
		userUUID,
	).Scan(&dbCredits, &dbPasswordHash, &dbDeletedAt)
	require.NoError(t, err)
	require.Equal(t, 0, dbCredits)
	require.Empty(t, dbPasswordHash)
	require.NotNil(t, dbDeletedAt)

	var nonNullUserLedger int
	err = pool.QueryRow(ctx,
		"SELECT count(*) FROM credit_ledger WHERE user_id = $1",
		userUUID,
	).Scan(&nonNullUserLedger)
	require.NoError(t, err)
	require.Equal(t, 0, nonNullUserLedger)

	var anonGrantCount int
	err = pool.QueryRow(ctx,
		"SELECT count(*) FROM credit_ledger WHERE reference_id = $1 AND kind = 'grant' AND user_id IS NULL",
		userUUID,
	).Scan(&anonGrantCount)
	require.NoError(t, err)
	require.Equal(t, 1, anonGrantCount)

	rec = execAuthHTTP(t, handler, http.MethodGet, "/api/v1/me", nil, remoteAddr, session1)
	require.Equal(t, http.StatusUnauthorized, rec.Code)

	rec = execAuthHTTP(t, handler, http.MethodPost, "/api/v1/auth/login", map[string]string{
		"email":          normEmail,
		"password":       password1,
		"turnstileToken": "tok",
	}, remoteAddr, nil)
	require.Equal(t, http.StatusUnauthorized, rec.Code)

	// 4. Immediately re-register with exact normalized email -> 201 Created, creditBalance == 0, no new grant row.
	rec = execAuthHTTP(t, handler, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email":          normEmail,
		"password":       password2,
		"turnstileToken": "tok",
	}, remoteAddr, nil)
	require.Equal(t, http.StatusCreated, rec.Code)

	var reg2 authUserEnvelope
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &reg2))
	require.Equal(t, reg1.User.ID, reg2.User.ID)
	require.Equal(t, normEmail, reg2.User.Email)
	require.Equal(t, 0, reg2.User.CreditBalance)
	session2 := findSessionCookie(t, rec)
	require.NotEmpty(t, session2.Value)

	var totalGrantCount int
	err = pool.QueryRow(ctx,
		"SELECT count(*) FROM credit_ledger WHERE kind = 'grant' AND (user_id = $1 OR reference_id = $1)",
		userUUID,
	).Scan(&totalGrantCount)
	require.NoError(t, err)
	require.Equal(t, 1, totalGrantCount)

	// 5. Login succeeds with new password and normalized/variant email, still creditBalance == 0.
	for _, loginEmail := range []string{normEmail, "FIRSTLAST+login@Gmail.com"} {
		rec = execAuthHTTP(t, handler, http.MethodPost, "/api/v1/auth/login", map[string]string{
			"email":          loginEmail,
			"password":       password2,
			"turnstileToken": "tok",
		}, remoteAddr, nil)
		require.Equal(t, http.StatusOK, rec.Code)

		var loginResp authUserEnvelope
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &loginResp))
		require.Equal(t, reg1.User.ID, loginResp.User.ID)
		require.Equal(t, normEmail, loginResp.User.Email)
		require.Equal(t, 0, loginResp.User.CreditBalance)
	}

	// 6. DELETE /api/v1/me again, then immediately re-register with a different Gmail dot/plus variant -> 201, creditBalance == 0.
	rec = execAuthHTTP(t, handler, http.MethodDelete, "/api/v1/me", nil, remoteAddr, session2)
	require.Equal(t, http.StatusOK, rec.Code)

	rec = execAuthHTTP(t, handler, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email":          "f.i.r.s.t.l.a.s.t+again@gmail.com",
		"password":       password3,
		"turnstileToken": "tok",
	}, remoteAddr, nil)
	require.Equal(t, http.StatusCreated, rec.Code)

	var reg3 authUserEnvelope
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &reg3))
	require.Equal(t, reg1.User.ID, reg3.User.ID)
	require.Equal(t, normEmail, reg3.User.Email)
	require.Equal(t, 0, reg3.User.CreditBalance)
	session3 := findSessionCookie(t, rec)

	rec = execAuthHTTP(t, handler, http.MethodGet, "/api/v1/me", nil, remoteAddr, session3)
	require.Equal(t, http.StatusOK, rec.Code)
	var me3 authUserEnvelope
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &me3))
	require.Equal(t, 0, me3.User.CreditBalance)

	err = pool.QueryRow(ctx,
		"SELECT count(*) FROM credit_ledger WHERE kind = 'grant' AND (user_id = $1 OR reference_id = $1)",
		userUUID,
	).Scan(&totalGrantCount)
	require.NoError(t, err)
	require.Equal(t, 1, totalGrantCount)
}

func TestAuthSoftDelete_ExpiredOver30DaysRestoresStartingCredits(t *testing.T) {
	pool, _, handler := setupAuthRouterE2E(t)
	ctx := context.Background()

	const (
		remoteAddr = "198.51.100.60:1234"
		normEmail  = "expireduser@gmail.com"
		password1  = "expired-initial-password-1"
		password2  = "expired-reregister-password-2"
	)

	// 1. Register initial user -> 201 Created, 5 credits.
	rec := execAuthHTTP(t, handler, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email":          "Expired.User+initial@Gmail.com",
		"password":       password1,
		"turnstileToken": "tok",
	}, remoteAddr, nil)
	require.Equal(t, http.StatusCreated, rec.Code)

	var reg1 authUserEnvelope
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &reg1))
	require.Equal(t, normEmail, reg1.User.Email)
	require.Equal(t, domain.StartingCredits, reg1.User.CreditBalance)
	session1 := findSessionCookie(t, rec)
	oldUserUUID := uuid.MustParse(reg1.User.ID)

	// 2. Soft-delete account.
	rec = execAuthHTTP(t, handler, http.MethodDelete, "/api/v1/me", nil, remoteAddr, session1)
	require.Equal(t, http.StatusOK, rec.Code)

	// 3. Backdate deleted_at beyond the 30-day retention window.
	tag, err := pool.Exec(ctx,
		"UPDATE users SET deleted_at = now() - interval '31 days' WHERE id = $1",
		oldUserUUID,
	)
	require.NoError(t, err)
	require.Equal(t, int64(1), tag.RowsAffected())

	// 4. Re-register -> 201 Created with new user ID, restored 5 credits, and new grant ledger row.
	rec = execAuthHTTP(t, handler, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email":          normEmail,
		"password":       password2,
		"turnstileToken": "tok",
	}, remoteAddr, nil)
	require.Equal(t, http.StatusCreated, rec.Code)

	var reg2 authUserEnvelope
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &reg2))
	require.NotEmpty(t, reg2.User.ID)
	require.NotEqual(t, reg1.User.ID, reg2.User.ID)
	require.Equal(t, normEmail, reg2.User.Email)
	require.Equal(t, domain.StartingCredits, reg2.User.CreditBalance)
	session2 := findSessionCookie(t, rec)

	newUserUUID := uuid.MustParse(reg2.User.ID)

	var oldExists bool
	err = pool.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM users WHERE id = $1)", oldUserUUID).Scan(&oldExists)
	require.NoError(t, err)
	require.False(t, oldExists)

	var newCredits int
	var newDeletedAt *string
	err = pool.QueryRow(ctx,
		"SELECT credit_balance, deleted_at::text FROM users WHERE id = $1",
		newUserUUID,
	).Scan(&newCredits, &newDeletedAt)
	require.NoError(t, err)
	require.Equal(t, domain.StartingCredits, newCredits)
	require.Nil(t, newDeletedAt)

	var newGrantCount int
	err = pool.QueryRow(ctx,
		"SELECT count(*) FROM credit_ledger WHERE user_id = $1 AND kind = 'grant' AND delta = $2 AND reference_id = $1",
		newUserUUID, domain.StartingCredits,
	).Scan(&newGrantCount)
	require.NoError(t, err)
	require.Equal(t, 1, newGrantCount)

	// Verify /me and login reflect restored 5 credits.
	rec = execAuthHTTP(t, handler, http.MethodGet, "/api/v1/me", nil, remoteAddr, session2)
	require.Equal(t, http.StatusOK, rec.Code)
	var me2 authUserEnvelope
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &me2))
	require.Equal(t, domain.StartingCredits, me2.User.CreditBalance)

	rec = execAuthHTTP(t, handler, http.MethodPost, "/api/v1/auth/login", map[string]string{
		"email":          normEmail,
		"password":       password2,
		"turnstileToken": "tok",
	}, remoteAddr, nil)
	require.Equal(t, http.StatusOK, rec.Code)
}

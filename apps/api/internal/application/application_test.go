package application_test

import (
	"context"
	"encoding/hex"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/bow/intraview/apps/api/internal/application"
	"github.com/bow/intraview/apps/api/internal/domain"
	"github.com/bow/intraview/apps/api/internal/infrastructure/security"
)

type ledgerRecord struct {
	userID      *string
	delta       int
	kind        domain.LedgerKind
	referenceID string
	note        string
}

type memStore struct {
	mu          sync.Mutex
	users       map[string]domain.User
	sessions    map[string]domain.Session
	resumes     map[string]domain.Resume
	jobs        map[string]domain.Job
	interviews  map[string]domain.Interview
	idempotency map[string]domain.IdempotencyRecord
	ledger      map[string]bool
	ledgerRows  []ledgerRecord
	daily       map[string]int
	riverSeq    int64
}

func newMemStore() *memStore {
	return &memStore{
		users:       make(map[string]domain.User),
		sessions:    make(map[string]domain.Session),
		resumes:     make(map[string]domain.Resume),
		jobs:        make(map[string]domain.Job),
		interviews:  make(map[string]domain.Interview),
		idempotency: make(map[string]domain.IdempotencyRecord),
		ledger:      make(map[string]bool),
		daily:       make(map[string]int),
	}
}

func (m *memStore) WithinTx(ctx context.Context, fn func(tx domain.Tx) error) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return fn(&memTx{m: m})
}

func (m *memStore) GetUserByEmail(_ context.Context, email string) (domain.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, u := range m.users {
		if u.Email == email && u.DeletedAt == nil {
			return u, nil
		}
	}
	return domain.User{}, domain.ErrNotFound
}

func (m *memStore) GetUserByID(_ context.Context, userID string) (domain.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	u, ok := m.users[userID]
	if !ok || u.DeletedAt != nil {
		return domain.User{}, domain.ErrNotFound
	}
	return u, nil
}

func (m *memStore) DeleteUser(ctx context.Context, userID string) error {
	return m.WithinTx(ctx, func(tx domain.Tx) error {
		return tx.DeleteUser(ctx, userID)
	})
}

func (m *memStore) GetDailyUsage(_ context.Context, resource string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.daily[resource], nil
}

func (m *memStore) GetIdempotencyKey(_ context.Context, userID, key string) (domain.IdempotencyRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.idempotency[userID+":"+key]
	if !ok {
		return domain.IdempotencyRecord{}, domain.ErrNotFound
	}
	return rec, nil
}

func (m *memStore) CreateSession(_ context.Context, sess domain.Session) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sessions[hex.EncodeToString(sess.TokenHash)] = sess
	return nil
}

func (m *memStore) GetSessionWithUser(_ context.Context, tokenHash []byte) (domain.Session, domain.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	sess, ok := m.sessions[hex.EncodeToString(tokenHash)]
	if !ok || !sess.ExpiresAt.After(time.Now().UTC()) {
		return domain.Session{}, domain.User{}, domain.ErrUnauthorized
	}
	u, ok := m.users[sess.UserID]
	if !ok || u.DeletedAt != nil {
		return domain.Session{}, domain.User{}, domain.ErrUnauthorized
	}
	return sess, u, nil
}

func (m *memStore) TouchSession(_ context.Context, tokenHash []byte, expiresAt, lastSeenAt time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := hex.EncodeToString(tokenHash)
	if sess, ok := m.sessions[k]; ok {
		sess.ExpiresAt = expiresAt
		sess.LastSeenAt = lastSeenAt
		m.sessions[k] = sess
	}
	return nil
}

func (m *memStore) DeleteSession(_ context.Context, tokenHash []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.sessions, hex.EncodeToString(tokenHash))
	return nil
}

func (m *memStore) CreateResume(_ context.Context, r domain.Resume) (domain.Resume, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.resumes[r.ID] = r
	return r, nil
}
func (m *memStore) GetResumeByID(_ context.Context, resumeID, userID string) (domain.Resume, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.resumes[resumeID]
	if !ok || r.UserID != userID {
		return domain.Resume{}, domain.ErrNotFound
	}
	return r, nil
}
func (m *memStore) ListResumesByUser(context.Context, string) ([]domain.Resume, error) {
	return nil, nil
}
func (m *memStore) GetJobByID(_ context.Context, jobID, userID string) (domain.Job, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	j, ok := m.jobs[jobID]
	if !ok || j.UserID != userID {
		return domain.Job{}, domain.ErrNotFound
	}
	return j, nil
}
func (m *memStore) GetInterviewByID(context.Context, string, string) (domain.Interview, error) {
	return domain.Interview{}, domain.ErrNotFound
}
func (m *memStore) GetInterviewByRoomName(context.Context, string) (domain.Interview, error) {
	return domain.Interview{}, domain.ErrNotFound
}
func (m *memStore) TransitionInterviewStatus(context.Context, string, domain.InterviewStatus, domain.InterviewStatus) (domain.Interview, bool, error) {
	return domain.Interview{}, false, nil
}
func (m *memStore) MarkInterviewLive(context.Context, string) (domain.Interview, bool, error) {
	return domain.Interview{}, false, nil
}
func (m *memStore) UpdateInterviewHeartbeat(context.Context, string, []byte, int, int) error {
	return nil
}
func (m *memStore) CompleteInterviewToFinalizing(context.Context, string, []byte, int, int) (domain.Interview, bool, error) {
	return domain.Interview{}, false, nil
}
func (m *memStore) MoveLiveToFinalizing(context.Context, string) (domain.Interview, bool, error) {
	return domain.Interview{}, false, nil
}

type memTx struct{ m *memStore }

func (t *memTx) CreateUser(_ context.Context, u domain.User) (domain.User, error) {
	for _, existing := range t.m.users {
		if existing.Email == u.Email {
			return domain.User{}, domain.ErrEmailTaken
		}
	}
	if u.CreatedAt.IsZero() {
		u.CreatedAt = time.Now().UTC()
	}
	t.m.users[u.ID] = u
	return u, nil
}

func (t *memTx) GetUserByEmailIncludingDeletedForUpdate(_ context.Context, email string) (domain.User, error) {
	for _, u := range t.m.users {
		if u.Email == email {
			return u, nil
		}
	}
	return domain.User{}, domain.ErrNotFound
}

func (t *memTx) RestoreSoftDeletedUser(_ context.Context, userID, passwordHash string) (domain.User, error) {
	u, ok := t.m.users[userID]
	if !ok || u.DeletedAt == nil {
		return domain.User{}, domain.ErrNotFound
	}
	u.DeletedAt = nil
	u.PasswordHash = passwordHash
	u.CreditBalance = 0
	t.m.users[userID] = u
	return u, nil
}

func (t *memTx) DeleteUser(_ context.Context, userID string) error {
	u, ok := t.m.users[userID]
	if ok && u.DeletedAt == nil {
		now := time.Now().UTC()
		u.DeletedAt = &now
		u.CreditBalance = 0
		u.PasswordHash = ""
		t.m.users[userID] = u
	}
	for k, s := range t.m.sessions {
		if s.UserID == userID {
			delete(t.m.sessions, k)
		}
	}
	for k, r := range t.m.resumes {
		if r.UserID == userID {
			delete(t.m.resumes, k)
		}
	}
	for k, j := range t.m.jobs {
		if j.UserID == userID {
			delete(t.m.jobs, k)
		}
	}
	for k, iv := range t.m.interviews {
		if iv.UserID == userID {
			delete(t.m.interviews, k)
		}
	}
	for k, rec := range t.m.idempotency {
		if rec.UserID == userID {
			delete(t.m.idempotency, k)
		}
	}
	for i := range t.m.ledgerRows {
		if t.m.ledgerRows[i].userID != nil && *t.m.ledgerRows[i].userID == userID {
			t.m.ledgerRows[i].userID = nil
		}
	}
	return nil
}

func (t *memTx) HardDeleteUser(_ context.Context, userID string) error {
	delete(t.m.users, userID)
	return nil
}

func (t *memTx) DebitUserCredits(_ context.Context, userID string, cost int) (int, error) {
	u, ok := t.m.users[userID]
	if !ok || u.DeletedAt != nil || u.CreditBalance < cost {
		return 0, domain.ErrInsufficientCredits
	}
	u.CreditBalance -= cost
	t.m.users[userID] = u
	return u.CreditBalance, nil
}
func (t *memTx) CreditUserBalance(_ context.Context, userID string, amount int) (int, error) {
	u, ok := t.m.users[userID]
	if !ok || u.DeletedAt != nil {
		return 0, domain.ErrNotFound
	}
	u.CreditBalance += amount
	t.m.users[userID] = u
	return u.CreditBalance, nil
}
func (t *memTx) InsertCreditLedger(_ context.Context, _ string, userID *string, delta int, kind domain.LedgerKind, referenceID, note string) (bool, error) {
	k := referenceID + ":" + string(kind)
	if t.m.ledger[k] {
		return false, nil
	}
	t.m.ledger[k] = true
	var uidCopy *string
	if userID != nil {
		v := *userID
		uidCopy = &v
	}
	t.m.ledgerRows = append(t.m.ledgerRows, ledgerRecord{
		userID:      uidCopy,
		delta:       delta,
		kind:        kind,
		referenceID: referenceID,
		note:        note,
	})
	return true, nil
}
func (t *memTx) IncrementDailyUsageIfUnderCap(_ context.Context, resource string, cap int) (int, error) {
	if t.m.daily[resource] >= cap {
		return 0, domain.ErrDailyCapReached
	}
	t.m.daily[resource]++
	return t.m.daily[resource], nil
}
func (t *memTx) TryInsertIdempotencyKey(_ context.Context, userID, key, requestHash string) (bool, domain.IdempotencyRecord, error) {
	k := userID + ":" + key
	if rec, ok := t.m.idempotency[k]; ok {
		return false, rec, nil
	}
	rec := domain.IdempotencyRecord{UserID: userID, Key: key, RequestHash: requestHash}
	t.m.idempotency[k] = rec
	return true, rec, nil
}
func (t *memTx) CompleteIdempotencyKey(_ context.Context, userID, key string, status int, body []byte) error {
	k := userID + ":" + key
	rec := t.m.idempotency[k]
	rec.ResponseStatus = &status
	rec.ResponseBody = body
	t.m.idempotency[k] = rec
	return nil
}
func (t *memTx) CreateJob(_ context.Context, job domain.Job) (domain.Job, error) {
	t.m.jobs[job.ID] = job
	return job, nil
}
func (t *memTx) FailJob(context.Context, string, string) (bool, error) { return true, nil }
func (t *memTx) CreateInterview(_ context.Context, i domain.Interview) (domain.Interview, error) {
	t.m.interviews[i.ID] = i
	return i, nil
}
func (t *memTx) TransitionInterviewStatus(context.Context, string, domain.InterviewStatus, domain.InterviewStatus) (domain.Interview, bool, error) {
	return domain.Interview{}, false, nil
}
func (t *memTx) ExpireUnstartedInterview(context.Context, string) (domain.Interview, bool, error) {
	return domain.Interview{}, false, nil
}
func (t *memTx) CompleteInterviewToFinalizing(context.Context, string, []byte, int, int) (domain.Interview, bool, error) {
	return domain.Interview{}, false, nil
}
func (t *memTx) MoveLiveToFinalizing(context.Context, string) (domain.Interview, bool, error) {
	return domain.Interview{}, false, nil
}
func (t *memTx) FinalizeInterviewCompleted(context.Context, string, []byte) (domain.Interview, bool, error) {
	return domain.Interview{}, false, nil
}
func (t *memTx) FinalizeInterviewAbandoned(context.Context, string) (domain.Interview, bool, error) {
	return domain.Interview{}, false, nil
}
func (t *memTx) EnqueueRoastOrImprove(context.Context, string, string, string, domain.ActionType, string) (int64, error) {
	t.m.riverSeq++
	return t.m.riverSeq, nil
}
func (t *memTx) EnqueueInterviewWatchdog(context.Context, string, time.Duration, string) error {
	return nil
}
func (t *memTx) EnqueueInterviewReaper(context.Context, string, time.Duration, string) error {
	return nil
}
func (t *memTx) EnqueueFinalizeInterview(context.Context, string, string) error { return nil }

type stubHasher struct{}

func (stubHasher) Hash(_ context.Context, password string) (string, error) {
	return "hashed:" + password, nil
}

func (stubHasher) Verify(_ context.Context, password, encodedHash string) (bool, error) {
	return encodedHash != "" && encodedHash == "hashed:"+password, nil
}

type noopTurnstile struct{}

func (noopTurnstile) Verify(context.Context, string, string) error { return nil }

func TestRefundTxIdempotent(t *testing.T) {
	store := newMemStore()
	store.users["u1"] = domain.User{ID: "u1", CreditBalance: 2}

	ctx := context.Background()
	var refunded1, refunded2 bool
	_ = store.WithinTx(ctx, func(tx domain.Tx) error {
		var err error
		refunded1, err = application.RefundTx(ctx, tx, "ref-1", "u1", 3, "no worker")
		return err
	})
	_ = store.WithinTx(ctx, func(tx domain.Tx) error {
		var err error
		refunded2, err = application.RefundTx(ctx, tx, "ref-1", "u1", 3, "duplicate")
		return err
	})

	if !refunded1 || refunded2 {
		t.Fatalf("refunded1=%v refunded2=%v; want true, false", refunded1, refunded2)
	}
	if got := store.users["u1"].CreditBalance; got != 5 {
		t.Fatalf("balance = %d, want 5", got)
	}
}

func TestJobEnqueueIdempotencyCapsAndKillSwitch(t *testing.T) {
	store := newMemStore()
	store.users["u1"] = domain.User{ID: "u1", CreditBalance: 1}
	store.resumes["r1"] = domain.Resume{ID: "r1", UserID: "u1"}

	cfg := application.DefaultConfig()
	cfg.DailyCaps.Roasts = 2
	svc := application.NewJobService(store, cfg)
	ctx := context.Background()

	// 1. Replay same key returns same jobId without second debit.
	res1, replayed1, err := svc.Enqueue(ctx, "u1", "r1", domain.ActionRoast, "key-1", "")
	if err != nil || replayed1 || res1.JobID == "" {
		t.Fatalf("first Enqueue = (%+v, %v, %v)", res1, replayed1, err)
	}
	res2, replayed2, err := svc.Enqueue(ctx, "u1", "r1", domain.ActionRoast, "key-1", "")
	if err != nil || !replayed2 || res2.JobID != res1.JobID {
		t.Fatalf("replay Enqueue = (%+v, %v, %v); want same jobId and replayed=true", res2, replayed2, err)
	}

	// 2. Reusing key with different action/payload -> ErrIdempotencyConflict.
	_, _, err = svc.Enqueue(ctx, "u1", "r1", domain.ActionImprove, "key-1", "")
	if !errors.Is(err, domain.ErrIdempotencyConflict) {
		t.Fatalf("conflict err = %v, want ErrIdempotencyConflict", err)
	}

	// 3. New key with 0 balance -> ErrInsufficientCredits.
	_, _, err = svc.Enqueue(ctx, "u1", "r1", domain.ActionRoast, "key-2", "")
	if !errors.Is(err, domain.ErrInsufficientCredits) {
		t.Fatalf("insufficient credits err = %v, want ErrInsufficientCredits", err)
	}

	// 4. Kill switch blocks before TX.
	cfg.KillSwitches.DisableLLMJobs = true
	svcKill := application.NewJobService(store, cfg)
	_, _, err = svcKill.Enqueue(ctx, "u1", "r1", domain.ActionRoast, "key-3", "")
	if !errors.Is(err, domain.ErrKillSwitchActive) {
		t.Fatalf("kill switch err = %v, want ErrKillSwitchActive", err)
	}
}

func TestAuthService_EmailNormalizationAndRateLimiting(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	store := newMemStore()
	fixedNow := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	limiter := security.NewInMemoryRateLimiterWithClock(func() time.Time { return fixedNow })
	svc := application.NewAuthService(store, stubHasher{}, noopTurnstile{}, limiter, application.DefaultConfig())

	// Register with mixed case, Gmail dots, and +alias.
	regRes, err := svc.Register(ctx, "  Alice.Bob+tag1@Gmail.com ", "super-secret-pw", "tok", "198.51.100.1")
	require.NoError(t, err)
	require.Equal(t, "alicebob@gmail.com", regRes.User.Email)
	require.Equal(t, domain.StartingCredits, regRes.User.CreditBalance)

	// Attempting to register another Gmail dot/+ alias variant fails with ErrEmailTaken (and consumes normalized email bucket).
	_, err = svc.Register(ctx, "a.l.i.c.e.b.o.b+tag2@gmail.com", "super-secret-pw", "tok", "198.51.100.2")
	require.ErrorIs(t, err, domain.ErrEmailTaken)

	// Third attempt from yet another IP is also allowed by IP limiter, hits ErrEmailTaken.
	_, err = svc.Register(ctx, "ALICEBOB+tag3@gmail.com", "super-secret-pw", "tok", "198.51.100.3")
	require.ErrorIs(t, err, domain.ErrEmailTaken)

	// Fourth attempt with equivalent gmail.com variant across a fresh IP hits reg:email: rate limit (3/hr).
	_, err = svc.Register(ctx, "alice.bob+tag4@gmail.com", "super-secret-pw", "tok", "198.51.100.4")
	require.ErrorIs(t, err, domain.ErrRateLimited)

	// Login succeeds with any normalized variant.
	loginRes, err := svc.Login(ctx, "Alice.B.o.b+anything@GMAIL.com", "super-secret-pw", "tok", "198.51.100.5")
	require.NoError(t, err)
	require.Equal(t, regRes.User.ID, loginRes.User.ID)
	require.Equal(t, "alicebob@gmail.com", loginRes.User.Email)

	// Googlemail also strips dots and + aliases.
	gRes, err := svc.Register(ctx, "A.B.C+tag@Googlemail.com", "super-secret-pw", "tok", "198.51.100.6")
	require.NoError(t, err)
	require.Equal(t, "abc@googlemail.com", gRes.User.Email)

	// Non-Gmail domains preserve dots while stripping + aliases.
	corpRes, err := svc.Register(ctx, "First.Last+alias@Company.com", "super-secret-pw", "tok", "198.51.100.7")
	require.NoError(t, err)
	require.Equal(t, "first.last@company.com", corpRes.User.Email)
}

func TestAuthService_SoftDeleteAnd30DayRestorationLifecycle(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	store := newMemStore()
	fixedNow := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	limiter := security.NewInMemoryRateLimiterWithClock(func() time.Time { return fixedNow })
	cfg := application.DefaultConfig()
	cfg.DailyCaps.Signups = 100
	svc := application.NewAuthService(store, stubHasher{}, noopTurnstile{}, limiter, cfg)

	// 1. Fresh signup grants StartingCredits (5) + 1 grant ledger row.
	regRes, err := svc.Register(ctx, "Jane.Doe+initial@gmail.com", "first-password-123", "tok", "203.0.113.1")
	require.NoError(t, err)
	require.Equal(t, "janedoe@gmail.com", regRes.User.Email)
	require.Equal(t, domain.StartingCredits, regRes.User.CreditBalance)
	require.Len(t, store.ledgerRows, 1)

	_, err = svc.AuthenticateSession(ctx, regRes.SessionToken)
	require.NoError(t, err)

	// 2. Soft-delete wipes sessions, sets credits = 0, clears passwordHash, retains normalized email.
	require.NoError(t, svc.DeleteMe(ctx, regRes.User.ID))

	_, err = svc.AuthenticateSession(ctx, regRes.SessionToken)
	require.ErrorIs(t, err, domain.ErrUnauthorized)

	stored := store.users[regRes.User.ID]
	require.NotNil(t, stored.DeletedAt)
	require.Equal(t, 0, stored.CreditBalance)
	require.Empty(t, stored.PasswordHash)
	require.Equal(t, "janedoe@gmail.com", stored.Email)

	// Login must reject soft-deleted accounts.
	_, err = svc.Login(ctx, "janedoe@gmail.com", "first-password-123", "tok", "203.0.113.1")
	require.ErrorIs(t, err, domain.ErrInvalidCredentials)

	// 3. Re-signup within 30 days using an equivalent variant restores existing account with 0 credits and no new grant ledger row.
	restoredRes, err := svc.Register(ctx, "j.a.n.e.doe+retry@gmail.com", "second-password-123", "tok", "203.0.113.2")
	require.NoError(t, err)
	require.Equal(t, regRes.User.ID, restoredRes.User.ID)
	require.Equal(t, "janedoe@gmail.com", restoredRes.User.Email)
	require.Equal(t, 0, restoredRes.User.CreditBalance)
	require.Len(t, store.ledgerRows, 1) // no fresh grant row

	// Login works with the new password and restored session works.
	_, err = svc.AuthenticateSession(ctx, restoredRes.SessionToken)
	require.NoError(t, err)
	loginRestored, err := svc.Login(ctx, "JANEDOE@gmail.com", "second-password-123", "tok", "203.0.113.3")
	require.NoError(t, err)
	require.Equal(t, 0, loginRestored.User.CreditBalance)

	// 4. Soft-delete older than 30 days (not yet swept) -> HardDeleteUser + fresh user with 5 credits + new grant ledger row.
	require.NoError(t, svc.DeleteMe(ctx, regRes.User.ID))
	expiredAt := time.Now().UTC().Add(-31 * 24 * time.Hour)
	u := store.users[regRes.User.ID]
	u.DeletedAt = &expiredAt
	store.users[regRes.User.ID] = u

	freshAfterExpiry, err := svc.Register(ctx, "janedoe+after30@gmail.com", "third-password-123", "tok", "203.0.113.4")
	require.NoError(t, err)
	require.NotEqual(t, regRes.User.ID, freshAfterExpiry.User.ID)
	require.Equal(t, domain.StartingCredits, freshAfterExpiry.User.CreditBalance)
	require.Len(t, store.ledgerRows, 2)
	_, oldStillExists := store.users[regRes.User.ID]
	require.False(t, oldStillExists)
}

type spyLLM struct {
	calls int
}

func (s *spyLLM) RoastResume(context.Context, string) (domain.RoastResult, string, error) {
	return domain.RoastResult{}, "", nil
}

func (s *spyLLM) ImproveResume(context.Context, string) (domain.ImproveResult, string, error) {
	return domain.ImproveResult{}, "", nil
}

func (s *spyLLM) GenerateInterviewQuestions(context.Context, string, string, int) ([]domain.LiveKitQuestion, error) {
	s.calls++
	return []domain.LiveKitQuestion{{Index: 1, Topic: "Go", Text: "Explain goroutines."}}, nil
}

func (s *spyLLM) ScoreInterview(context.Context, string, []domain.TranscriptTurn) (domain.InterviewEvaluation, error) {
	return domain.InterviewEvaluation{}, nil
}

type spyLiveKit struct {
	createRoomCalls int
	mintTokenCalls  int
	dispatchCalls   int
}

func (s *spyLiveKit) CreateRoom(context.Context, string, int, int) error {
	s.createRoomCalls++
	return nil
}

func (s *spyLiveKit) MintParticipantToken(context.Context, string, string, string, time.Duration) (string, error) {
	s.mintTokenCalls++
	return "lk-token", nil
}

func (s *spyLiveKit) DispatchAgent(context.Context, string, []byte) error {
	s.dispatchCalls++
	return nil
}

func (s *spyLiveKit) WSURL() string {
	return "wss://lk.example.test"
}

type noopWorkerControl struct{}

func (noopWorkerControl) Healthz(context.Context) error { return nil }
func (noopWorkerControl) JoinInterview(context.Context, string, string, domain.InterviewPlan) error {
	return nil
}

func TestInterviewServiceStart_RejectsZeroCreditAndDailyCappedBeforeExternalCalls(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	t.Run("zero_credits_does_not_call_llm_or_livekit", func(t *testing.T) {
		t.Parallel()
		store := newMemStore()
		store.users["u-zero"] = domain.User{ID: "u-zero", Email: "zero@example.com", CreditBalance: 0}
		store.resumes["r-1"] = domain.Resume{ID: "r-1", UserID: "u-zero", ExtractedText: "Resume text"}

		llm := &spyLLM{}
		lk := &spyLiveKit{}
		svc := application.NewInterviewService(store, lk, noopWorkerControl{}, llm, application.DefaultConfig())

		_, _, err := svc.Start(ctx, "u-zero", "r-1", "balanced", 5, "idem-zero", "")
		require.ErrorIs(t, err, domain.ErrInsufficientCredits)
		require.Equal(t, 0, llm.calls)
		require.Equal(t, 0, lk.mintTokenCalls)
		require.Equal(t, 0, lk.createRoomCalls)
	})

	t.Run("daily_cap_zero_does_not_call_llm_or_livekit", func(t *testing.T) {
		t.Parallel()
		store := newMemStore()
		store.users["u-rich"] = domain.User{ID: "u-rich", Email: "rich@example.com", CreditBalance: 10}
		store.resumes["r-1"] = domain.Resume{ID: "r-1", UserID: "u-rich", ExtractedText: "Resume text"}

		cfg := application.DefaultConfig()
		cfg.DailyCaps.Interviews = 0
		llm := &spyLLM{}
		lk := &spyLiveKit{}
		svc := application.NewInterviewService(store, lk, noopWorkerControl{}, llm, cfg)

		_, _, err := svc.Start(ctx, "u-rich", "r-1", "balanced", 5, "idem-cap0", "")
		require.ErrorIs(t, err, domain.ErrDailyCapReached)
		require.Equal(t, 0, llm.calls)
		require.Equal(t, 0, lk.mintTokenCalls)
		require.Equal(t, 0, lk.createRoomCalls)
	})

	t.Run("daily_cap_exhausted_does_not_call_llm_or_livekit", func(t *testing.T) {
		t.Parallel()
		store := newMemStore()
		store.users["u-rich"] = domain.User{ID: "u-rich", Email: "rich@example.com", CreditBalance: 10}
		store.resumes["r-1"] = domain.Resume{ID: "r-1", UserID: "u-rich", ExtractedText: "Resume text"}
		store.daily[string(domain.ActionInterview)] = 1

		cfg := application.DefaultConfig()
		cfg.DailyCaps.Interviews = 1
		llm := &spyLLM{}
		lk := &spyLiveKit{}
		svc := application.NewInterviewService(store, lk, noopWorkerControl{}, llm, cfg)

		_, _, err := svc.Start(ctx, "u-rich", "r-1", "balanced", 5, "idem-cap1", "")
		require.ErrorIs(t, err, domain.ErrDailyCapReached)
		require.Equal(t, 0, llm.calls)
		require.Equal(t, 0, lk.mintTokenCalls)
		require.Equal(t, 0, lk.createRoomCalls)
	})

	t.Run("idempotent_replay_succeeds_even_after_credits_spent_and_does_not_recall_external", func(t *testing.T) {
		t.Parallel()
		store := newMemStore()
		cost, err := domain.CreditCost(domain.ActionInterview)
		require.NoError(t, err)
		store.users["u-one"] = domain.User{ID: "u-one", Email: "one@example.com", CreditBalance: cost}
		store.resumes["r-1"] = domain.Resume{ID: "r-1", UserID: "u-one", ExtractedText: "Resume text"}

		cfg := application.DefaultConfig()
		cfg.DailyCaps.Interviews = 1
		llm := &spyLLM{}
		lk := &spyLiveKit{}
		svc := application.NewInterviewService(store, lk, noopWorkerControl{}, llm, cfg)

		first, replayed, err := svc.Start(ctx, "u-one", "r-1", "balanced", 5, "idem-replay", "")
		require.NoError(t, err)
		require.False(t, replayed)
		require.Equal(t, 1, llm.calls)
		require.Equal(t, 1, lk.mintTokenCalls)
		require.Equal(t, 1, lk.createRoomCalls)
		require.Equal(t, 0, store.users["u-one"].CreditBalance)

		// Replay with same key succeeds even though user now has 0 credits and daily cap is reached.
		second, replayed, err := svc.Start(ctx, "u-one", "r-1", "balanced", 5, "idem-replay", "")
		require.NoError(t, err)
		require.True(t, replayed)
		require.Equal(t, first, second)
		require.Equal(t, 1, llm.calls)
		require.Equal(t, 1, lk.mintTokenCalls)
		require.Equal(t, 1, lk.createRoomCalls)
	})
}

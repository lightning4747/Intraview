package application_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/bow/intraview/apps/api/internal/application"
	"github.com/bow/intraview/apps/api/internal/domain"
)

type memStore struct {
	mu          sync.Mutex
	users       map[string]domain.User
	resumes     map[string]domain.Resume
	jobs        map[string]domain.Job
	interviews  map[string]domain.Interview
	idempotency map[string]domain.IdempotencyRecord
	ledger      map[string]bool
	daily       map[string]int
	riverSeq    int64
}

func newMemStore() *memStore {
	return &memStore{
		users:       make(map[string]domain.User),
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
	for _, u := range m.users {
		if u.Email == email {
			return u, nil
		}
	}
	return domain.User{}, domain.ErrNotFound
}

func (m *memStore) GetUserByID(_ context.Context, userID string) (domain.User, error) {
	u, ok := m.users[userID]
	if !ok {
		return domain.User{}, domain.ErrNotFound
	}
	return u, nil
}

func (m *memStore) DeleteUser(_ context.Context, userID string) error {
	delete(m.users, userID)
	return nil
}

func (m *memStore) CreateSession(context.Context, domain.Session) error { return nil }
func (m *memStore) GetSessionWithUser(context.Context, []byte) (domain.Session, domain.User, error) {
	return domain.Session{}, domain.User{}, domain.ErrUnauthorized
}
func (m *memStore) TouchSession(context.Context, []byte, time.Time, time.Time) error { return nil }
func (m *memStore) DeleteSession(context.Context, []byte) error                     { return nil }
func (m *memStore) CreateResume(_ context.Context, r domain.Resume) (domain.Resume, error) {
	m.resumes[r.ID] = r
	return r, nil
}
func (m *memStore) GetResumeByID(_ context.Context, resumeID, userID string) (domain.Resume, error) {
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
	t.m.users[u.ID] = u
	return u, nil
}
func (t *memTx) DeleteUser(_ context.Context, userID string) error {
	delete(t.m.users, userID)
	return nil
}
func (t *memTx) DebitUserCredits(_ context.Context, userID string, cost int) (int, error) {
	u, ok := t.m.users[userID]
	if !ok || u.CreditBalance < cost {
		return 0, domain.ErrInsufficientCredits
	}
	u.CreditBalance -= cost
	t.m.users[userID] = u
	return u.CreditBalance, nil
}
func (t *memTx) CreditUserBalance(_ context.Context, userID string, amount int) (int, error) {
	u, ok := t.m.users[userID]
	if !ok {
		return 0, domain.ErrNotFound
	}
	u.CreditBalance += amount
	t.m.users[userID] = u
	return u.CreditBalance, nil
}
func (t *memTx) InsertCreditLedger(_ context.Context, _ string, _ *string, _ int, kind domain.LedgerKind, referenceID, _ string) (bool, error) {
	k := referenceID + ":" + string(kind)
	if t.m.ledger[k] {
		return false, nil
	}
	t.m.ledger[k] = true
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
func (t *memTx) FinalizeInterviewCompleted(context.Context, string, []byte) (domain.Interview, bool, error) {
	return domain.Interview{}, false, nil
}
func (t *memTx) FinalizeInterviewAbandoned(context.Context, string) (domain.Interview, bool, error) {
	return domain.Interview{}, false, nil
}
func (t *memTx) EnqueueRoastOrImprove(context.Context, string, string, string, domain.ActionType, string, string) (int64, error) {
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
	res1, replayed1, err := svc.Enqueue(ctx, "u1", "r1", domain.ActionRoast, "medium", "key-1", "")
	if err != nil || replayed1 || res1.JobID == "" {
		t.Fatalf("first Enqueue = (%+v, %v, %v)", res1, replayed1, err)
	}
	res2, replayed2, err := svc.Enqueue(ctx, "u1", "r1", domain.ActionRoast, "medium", "key-1", "")
	if err != nil || !replayed2 || res2.JobID != res1.JobID {
		t.Fatalf("replay Enqueue = (%+v, %v, %v); want same jobId and replayed=true", res2, replayed2, err)
	}

	// 2. Reusing key with different payload -> ErrIdempotencyConflict.
	_, _, err = svc.Enqueue(ctx, "u1", "r1", domain.ActionRoast, "extra", "key-1", "")
	if !errors.Is(err, domain.ErrIdempotencyConflict) {
		t.Fatalf("conflict err = %v, want ErrIdempotencyConflict", err)
	}

	// 3. New key with 0 balance -> ErrInsufficientCredits.
	_, _, err = svc.Enqueue(ctx, "u1", "r1", domain.ActionRoast, "medium", "key-2", "")
	if !errors.Is(err, domain.ErrInsufficientCredits) {
		t.Fatalf("insufficient credits err = %v, want ErrInsufficientCredits", err)
	}

	// 4. Kill switch blocks before TX.
	cfg.KillSwitches.DisableLLMJobs = true
	svcKill := application.NewJobService(store, cfg)
	_, _, err = svcKill.Enqueue(ctx, "u1", "r1", domain.ActionRoast, "medium", "key-3", "")
	if !errors.Is(err, domain.ErrKillSwitchActive) {
		t.Fatalf("kill switch err = %v, want ErrKillSwitchActive", err)
	}
}

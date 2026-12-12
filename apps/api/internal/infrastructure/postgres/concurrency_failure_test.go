package postgres_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/bow/intraview/apps/api/internal/application"
	"github.com/bow/intraview/apps/api/internal/domain"
	pgstore "github.com/bow/intraview/apps/api/internal/infrastructure/postgres"
	"github.com/bow/intraview/apps/api/internal/infrastructure/postgres/gen"
	"github.com/bow/intraview/apps/api/internal/infrastructure/queue"
)

type stubLLMProvider struct {
	roastErr error
	scoreErr error
}

func (s *stubLLMProvider) RoastResume(_ context.Context, _ string) (domain.RoastResult, string, error) {
	if s.roastErr != nil {
		return domain.RoastResult{}, "", s.roastErr
	}
	return domain.RoastResult{
		Verdict:     "Needs work",
		BurnScore:   5,
		Roasts:      []domain.RoastPoint{{Section: "Summary", Quote: "Passionate", Critique: "Generic"}},
		ClosingNote: "Tighten metrics.",
	}, "stub-model", nil
}

func (s *stubLLMProvider) ImproveResume(_ context.Context, _ string) (domain.ImproveResult, string, error) {
	return domain.ImproveResult{
		Summary:     "Stronger verbs",
		Suggestions: []domain.ImproveSuggestion{{Section: "Exp", Reason: "Impact", Before: "Did X", After: "Shipped X"}},
	}, "stub-model", nil
}

func (s *stubLLMProvider) GenerateInterviewQuestions(_ context.Context, _, _ string, count int) ([]domain.LiveKitQuestion, error) {
	out := make([]domain.LiveKitQuestion, 0, count)
	for i := 0; i < count; i++ {
		out = append(out, domain.LiveKitQuestion{
			Index: i,
			Topic: "Architecture",
			Text:  fmt.Sprintf("Question %d", i+1),
		})
	}
	return out, nil
}

func (s *stubLLMProvider) ScoreInterview(_ context.Context, _ string, _ []domain.TranscriptTurn) (domain.InterviewEvaluation, error) {
	if s.scoreErr != nil {
		return domain.InterviewEvaluation{}, s.scoreErr
	}
	return domain.InterviewEvaluation{
		OverallScore: 8,
		Summary:      "Solid answers",
	}, nil
}

type stubLiveKitClient struct{}

func (stubLiveKitClient) CreateRoom(_ context.Context, _ string, _, _ int) error { return nil }
func (stubLiveKitClient) MintParticipantToken(_ context.Context, _, _, _ string, _ time.Duration) (string, error) {
	return "lk-token", nil
}
func (stubLiveKitClient) DispatchAgent(_ context.Context, _ string, _ []byte) error { return nil }
func (stubLiveKitClient) WSURL() string                                             { return "wss://lk.example.test" }

type stubWorkerClient struct{}

func (stubWorkerClient) Healthz(_ context.Context) error { return nil }
func (stubWorkerClient) JoinInterview(_ context.Context, _, _ string, _ domain.InterviewPlan) error {
	return nil
}

func setupStoreAndRiver(t *testing.T, pool *pgxpool.Pool, llm domain.LLMProvider) (*pgstore.Store, *slog.Logger) {
	t.Helper()
	ctx := context.Background()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	store := pgstore.NewStore(pool)
	workers := queue.RegisterWorkers(store, store.Queries(), llm, llm, logger)
	rc, err := queue.NewRiverClient(ctx, pool, true, workers, logger)
	if err != nil {
		t.Fatalf("NewRiverClient: %v", err)
	}
	store.SetRiverClient(rc)
	return store, logger
}

func seedUserAndResume(t *testing.T, pool *pgxpool.Pool, credits int32) (uuid.UUID, uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	q := gen.New(pool)
	uid := uuid.New()
	rid := uuid.New()
	if _, err := q.CreateUser(ctx, gen.CreateUserParams{
		ID:            uid,
		Email:         fmt.Sprintf("user-%s@example.com", uid.String()[:8]),
		PasswordHash:  "argon2id$test",
		CreditBalance: credits,
	}); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	if _, err := q.CreateResume(ctx, gen.CreateResumeParams{
		ID:            rid,
		UserID:        uid,
		Title:         "resume.pdf",
		ExtractedText: "Senior Go engineer with distributed systems experience.",
		ContentSha256: "sha256-" + rid.String(),
		ExpiresAt:     time.Now().UTC().Add(7 * 24 * time.Hour),
	}); err != nil {
		t.Fatalf("CreateResume: %v", err)
	}
	return uid, rid
}

func countLedgerRows(t *testing.T, pool *pgxpool.Pool, userID uuid.UUID, kind string) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(),
		"SELECT count(*) FROM credit_ledger WHERE user_id = $1 AND kind = $2",
		userID, kind,
	).Scan(&n); err != nil {
		t.Fatalf("count credit_ledger: %v", err)
	}
	return n
}

func TestConcurrency_DistinctIdempotencyKeys_SingleCredit(t *testing.T) {
	pool, _ := setupTestPostgres(t)
	store, _ := setupStoreAndRiver(t, pool, &stubLLMProvider{})
	uid, rid := seedUserAndResume(t, pool, 1)

	svc := application.NewJobService(store, application.DefaultConfig())
	ctx := context.Background()

	const goroutines = 20
	start := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(goroutines)

	type result struct {
		resp     application.EnqueueJobResponse
		replayed bool
		err      error
	}
	results := make([]result, goroutines)

	for i := 0; i < goroutines; i++ {
		go func(idx int) {
			defer wg.Done()
			<-start
			resp, replayed, err := svc.Enqueue(
				ctx,
				uid.String(),
				rid.String(),
				domain.ActionRoast,
				fmt.Sprintf("distinct-key-%d-%s", idx, uuid.NewString()),
				"",
			)
			results[idx] = result{resp: resp, replayed: replayed, err: err}
		}(i)
	}
	close(start)
	wg.Wait()

	var succeeded, insufficient int
	for i, r := range results {
		switch {
		case r.err == nil:
			succeeded++
			if r.replayed {
				t.Fatalf("goroutine %d unexpectedly replayed", i)
			}
			if r.resp.JobID == "" {
				t.Fatalf("goroutine %d returned empty JobID", i)
			}
		case errors.Is(r.err, domain.ErrInsufficientCredits):
			insufficient++
		default:
			t.Fatalf("goroutine %d unexpected error: %v", i, r.err)
		}
	}

	if succeeded != 1 || insufficient != goroutines-1 {
		t.Fatalf("got succeeded=%d insufficient=%d; want 1 and %d", succeeded, insufficient, goroutines-1)
	}

	user, err := gen.New(pool).GetUserByID(ctx, uid)
	if err != nil {
		t.Fatalf("GetUserByID: %v", err)
	}
	if user.CreditBalance != 0 {
		t.Fatalf("final CreditBalance = %d; want 0", user.CreditBalance)
	}
	if got := countLedgerRows(t, pool, uid, "debit"); got != 1 {
		t.Fatalf("debit ledger rows = %d; want 1", got)
	}
}

func TestConcurrency_IdenticalIdempotencyKeys_SingleCredit(t *testing.T) {
	pool, _ := setupTestPostgres(t)
	store, _ := setupStoreAndRiver(t, pool, &stubLLMProvider{})
	uid, rid := seedUserAndResume(t, pool, 1)

	svc := application.NewJobService(store, application.DefaultConfig())
	ctx := context.Background()
	sharedKey := "shared-idem-key-" + uuid.NewString()

	const goroutines = 20
	start := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(goroutines)

	type result struct {
		resp     application.EnqueueJobResponse
		replayed bool
		err      error
	}
	results := make([]result, goroutines)

	for i := 0; i < goroutines; i++ {
		go func(idx int) {
			defer wg.Done()
			<-start
			resp, replayed, err := svc.Enqueue(
				ctx,
				uid.String(),
				rid.String(),
				domain.ActionRoast,
				sharedKey,
				"",
			)
			results[idx] = result{resp: resp, replayed: replayed, err: err}
		}(i)
	}
	close(start)
	wg.Wait()

	var executed, replayed int
	var jobID string
	for i, r := range results {
		if r.err != nil {
			t.Fatalf("goroutine %d unexpected error: %v", i, r.err)
		}
		if r.resp.JobID == "" {
			t.Fatalf("goroutine %d returned empty JobID", i)
		}
		if jobID == "" {
			jobID = r.resp.JobID
		} else if r.resp.JobID != jobID {
			t.Fatalf("goroutine %d returned JobID %q; want %q", i, r.resp.JobID, jobID)
		}
		if r.replayed {
			replayed++
		} else {
			executed++
		}
	}

	if executed != 1 || replayed != goroutines-1 {
		t.Fatalf("got executed=%d replayed=%d; want 1 and %d", executed, replayed, goroutines-1)
	}

	user, err := gen.New(pool).GetUserByID(ctx, uid)
	if err != nil {
		t.Fatalf("GetUserByID: %v", err)
	}
	if user.CreditBalance != 0 {
		t.Fatalf("final CreditBalance = %d; want 0", user.CreditBalance)
	}
	if got := countLedgerRows(t, pool, uid, "debit"); got != 1 {
		t.Fatalf("debit ledger rows = %d; want 1", got)
	}
}

func TestFailureInjection_LLMRetriesAndFinalRefund(t *testing.T) {
	pool, _ := setupTestPostgres(t)
	llmErr := errors.New("upstream 503 rate limited")
	failingLLM := &stubLLMProvider{roastErr: llmErr}
	store, logger := setupStoreAndRiver(t, pool, failingLLM)
	uid, rid := seedUserAndResume(t, pool, 2)

	ctx := context.Background()
	svc := application.NewJobService(store, application.DefaultConfig())
	resp, _, err := svc.Enqueue(ctx, uid.String(), rid.String(), domain.ActionRoast, "retry-key-1", "")
	if err != nil {
		t.Fatalf("Enqueue: %v", err)
	}

	worker := queue.NewRoastImproveWorker(store, store.Queries(), failingLLM, logger)
	args := queue.RoastImproveArgs{
		JobID:    resp.JobID,
		UserID:   uid.String(),
		ResumeID: rid.String(),
		Action:   string(domain.ActionRoast),
	}

	// Attempts 1 and 2 must fail without refunding.
	for attempt := 1; attempt <= 2; attempt++ {
		err := worker.Work(ctx, &river.Job[queue.RoastImproveArgs]{
			JobRow: &rivertype.JobRow{Attempt: attempt, MaxAttempts: 3},
			Args:   args,
		})
		if !errors.Is(err, llmErr) {
			t.Fatalf("attempt %d err = %v; want %v", attempt, err, llmErr)
		}
		jobRow, err := gen.New(pool).GetJobByIDInternal(ctx, uuid.MustParse(resp.JobID))
		if err != nil {
			t.Fatalf("GetJobByIDInternal attempt %d: %v", attempt, err)
		}
		if domain.JobStatus(jobRow.Status) != domain.JobStatusProcessing {
			t.Fatalf("attempt %d status = %s; want PROCESSING", attempt, jobRow.Status)
		}
		user, err := gen.New(pool).GetUserByID(ctx, uid)
		if err != nil {
			t.Fatalf("GetUserByID attempt %d: %v", attempt, err)
		}
		if user.CreditBalance != 1 {
			t.Fatalf("attempt %d balance = %d; want 1 (no early refund)", attempt, user.CreditBalance)
		}
		if got := countLedgerRows(t, pool, uid, "refund"); got != 0 {
			t.Fatalf("attempt %d refund rows = %d; want 0", attempt, got)
		}
	}

	// Attempt 3 (final) marks FAILED and issues a single RefundTx.
	err = worker.Work(ctx, &river.Job[queue.RoastImproveArgs]{
		JobRow: &rivertype.JobRow{Attempt: 3, MaxAttempts: 3},
		Args:   args,
	})
	if !errors.Is(err, llmErr) {
		t.Fatalf("attempt 3 err = %v; want %v", err, llmErr)
	}

	jobRow, err := gen.New(pool).GetJobByIDInternal(ctx, uuid.MustParse(resp.JobID))
	if err != nil {
		t.Fatalf("GetJobByIDInternal final: %v", err)
	}
	if domain.JobStatus(jobRow.Status) != domain.JobStatusFailed {
		t.Fatalf("final status = %s; want FAILED", jobRow.Status)
	}
	user, err := gen.New(pool).GetUserByID(ctx, uid)
	if err != nil {
		t.Fatalf("GetUserByID final: %v", err)
	}
	if user.CreditBalance != 2 {
		t.Fatalf("final balance = %d; want 2", user.CreditBalance)
	}
	if got := countLedgerRows(t, pool, uid, "refund"); got != 1 {
		t.Fatalf("final refund rows = %d; want 1", got)
	}
}

func TestFailureInjection_WatchdogRefundsWaitingForWorker(t *testing.T) {
	pool, _ := setupTestPostgres(t)
	llm := &stubLLMProvider{}
	store, logger := setupStoreAndRiver(t, pool, llm)
	uid, rid := seedUserAndResume(t, pool, 3)

	ctx := context.Background()
	svc := application.NewInterviewService(store, stubLiveKitClient{}, stubWorkerClient{}, llm, application.DefaultConfig())
	resp, _, err := svc.Start(ctx, uid.String(), rid.String(), "balanced", 5, "iv-watchdog-1", "")
	if err != nil {
		t.Fatalf("Start: %v", err)
	}

	iv, err := gen.New(pool).GetInterviewByIDInternal(ctx, uuid.MustParse(resp.InterviewID))
	if err != nil {
		t.Fatalf("GetInterviewByIDInternal: %v", err)
	}
	if domain.InterviewStatus(iv.Status) != domain.InterviewWaitingForWorker {
		t.Fatalf("status after Start = %s; want WAITING_FOR_WORKER", iv.Status)
	}

	watchdog := queue.NewInterviewWatchdogWorker(store, store.Queries(), logger)
	if err := watchdog.Work(ctx, &river.Job[queue.InterviewWatchdogArgs]{
		JobRow: &rivertype.JobRow{Attempt: 1, MaxAttempts: 3},
		Args:   queue.InterviewWatchdogArgs{InterviewID: resp.InterviewID},
	}); err != nil {
		t.Fatalf("Watchdog Work: %v", err)
	}

	iv, err = gen.New(pool).GetInterviewByIDInternal(ctx, uuid.MustParse(resp.InterviewID))
	if err != nil {
		t.Fatalf("GetInterviewByIDInternal after watchdog: %v", err)
	}
	if domain.InterviewStatus(iv.Status) != domain.InterviewRefunded {
		t.Fatalf("status after watchdog = %s; want REFUNDED", iv.Status)
	}
	user, err := gen.New(pool).GetUserByID(ctx, uid)
	if err != nil {
		t.Fatalf("GetUserByID: %v", err)
	}
	if user.CreditBalance != 3 {
		t.Fatalf("balance after watchdog = %d; want 3", user.CreditBalance)
	}
	if got := countLedgerRows(t, pool, uid, "refund"); got != 1 {
		t.Fatalf("refund ledger rows = %d; want 1", got)
	}
}

func TestFailureInjection_ReaperAndWebhookRefundZeroAnswerLive(t *testing.T) {
	pool, _ := setupTestPostgres(t)
	llm := &stubLLMProvider{}
	store, logger := setupStoreAndRiver(t, pool, llm)
	uid, rid := seedUserAndResume(t, pool, 3)

	ctx := context.Background()
	svc := application.NewInterviewService(store, stubLiveKitClient{}, stubWorkerClient{}, llm, application.DefaultConfig())
	resp, _, err := svc.Start(ctx, uid.String(), rid.String(), "balanced", 5, "iv-reaper-1", "")
	if err != nil {
		t.Fatalf("Start: %v", err)
	}

	moved, err := svc.MarkStarted(ctx, resp.InterviewID)
	if err != nil || !moved {
		t.Fatalf("MarkStarted = %v, %v; want true, nil", moved, err)
	}

	// Reaper fires while LIVE with answer_count = 0.
	reaper := queue.NewInterviewReaperWorker(store, store.Queries(), logger)
	if err := reaper.Work(ctx, &river.Job[queue.InterviewReaperArgs]{
		JobRow: &rivertype.JobRow{Attempt: 1, MaxAttempts: 3},
		Args:   queue.InterviewReaperArgs{InterviewID: resp.InterviewID},
	}); err != nil {
		t.Fatalf("Reaper Work: %v", err)
	}

	iv, err := gen.New(pool).GetInterviewByIDInternal(ctx, uuid.MustParse(resp.InterviewID))
	if err != nil {
		t.Fatalf("GetInterviewByIDInternal after reaper: %v", err)
	}
	if domain.InterviewStatus(iv.Status) != domain.InterviewFinalizing {
		t.Fatalf("status after reaper = %s; want FINALIZING", iv.Status)
	}

	// Duplicate LiveKit webhook after FINALIZING must be a safe no-op.
	if err := svc.HandleLiveKitWebhook(ctx, iv.LivekitRoomName, ""); err != nil {
		t.Fatalf("HandleLiveKitWebhook after FINALIZING: %v", err)
	}

	// Finalize worker sees answer_count == 0 -> ABANDONED_DISCONNECT -> REFUNDED.
	finalizer := queue.NewFinalizeInterviewWorker(store, store.Queries(), llm, logger)
	if err := finalizer.Work(ctx, &river.Job[queue.FinalizeInterviewArgs]{
		JobRow: &rivertype.JobRow{Attempt: 1, MaxAttempts: 3},
		Args:   queue.FinalizeInterviewArgs{InterviewID: resp.InterviewID},
	}); err != nil {
		t.Fatalf("Finalize Work: %v", err)
	}

	iv, err = gen.New(pool).GetInterviewByIDInternal(ctx, uuid.MustParse(resp.InterviewID))
	if err != nil {
		t.Fatalf("GetInterviewByIDInternal after finalize: %v", err)
	}
	if domain.InterviewStatus(iv.Status) != domain.InterviewRefunded {
		t.Fatalf("status after finalize = %s; want REFUNDED", iv.Status)
	}
	user, err := gen.New(pool).GetUserByID(ctx, uid)
	if err != nil {
		t.Fatalf("GetUserByID: %v", err)
	}
	if user.CreditBalance != 3 {
		t.Fatalf("balance after finalize = %d; want 3", user.CreditBalance)
	}
	if got := countLedgerRows(t, pool, uid, "refund"); got != 1 {
		t.Fatalf("refund ledger rows = %d; want 1", got)
	}
}

func TestFailureInjection_ReplayRefundTxIdempotent(t *testing.T) {
	pool, _ := setupTestPostgres(t)
	store, _ := setupStoreAndRiver(t, pool, &stubLLMProvider{})
	uid, _ := seedUserAndResume(t, pool, 1)
	refID := uuid.NewString()
	ctx := context.Background()

	var inserted1, inserted2 bool
	if err := store.WithinTx(ctx, func(tx domain.Tx) error {
		var err error
		inserted1, err = application.RefundTx(ctx, tx, refID, uid.String(), 3, "first refund")
		return err
	}); err != nil {
		t.Fatalf("first RefundTx: %v", err)
	}

	if err := store.WithinTx(ctx, func(tx domain.Tx) error {
		var err error
		inserted2, err = application.RefundTx(ctx, tx, refID, uid.String(), 3, "duplicate refund")
		return err
	}); err != nil {
		t.Fatalf("second RefundTx: %v", err)
	}

	if !inserted1 || inserted2 {
		t.Fatalf("inserted1=%v inserted2=%v; want true, false", inserted1, inserted2)
	}

	user, err := gen.New(pool).GetUserByID(ctx, uid)
	if err != nil {
		t.Fatalf("GetUserByID: %v", err)
	}
	if user.CreditBalance != 4 {
		t.Fatalf("CreditBalance = %d; want 4 (1 + 3 once)", user.CreditBalance)
	}
	if got := countLedgerRows(t, pool, uid, "refund"); got != 1 {
		t.Fatalf("refund ledger rows = %d; want 1", got)
	}
}

func TestFailureInjection_RollbackBetweenEnqueueAndCommit(t *testing.T) {
	pool, _ := setupTestPostgres(t)
	store, _ := setupStoreAndRiver(t, pool, &stubLLMProvider{})
	uid, rid := seedUserAndResume(t, pool, 5)
	ctx := context.Background()

	simulatedCrash := errors.New("simulated crash before commit")
	jobID := uuid.NewString()
	uidStr := uid.String()

	err := store.WithinTx(ctx, func(tx domain.Tx) error {
		if _, err := tx.DebitUserCredits(ctx, uidStr, 1); err != nil {
			return err
		}
		if _, err := tx.InsertCreditLedger(ctx, uuid.NewString(), &uidStr, -1, domain.LedgerKindDebit, jobID, "debit"); err != nil {
			return err
		}
		riverJobID, err := tx.EnqueueRoastOrImprove(ctx, jobID, uidStr, rid.String(), domain.ActionRoast, "")
		if err != nil {
			return err
		}
		if _, err := tx.CreateJob(ctx, domain.Job{
			ID:         jobID,
			UserID:     uidStr,
			ResumeID:   rid.String(),
			RiverJobID: &riverJobID,
			ActionType: domain.ActionRoast,
			Status:     domain.JobStatusPending,
		}); err != nil {
			return err
		}
		return simulatedCrash
	})
	if !errors.Is(err, simulatedCrash) {
		t.Fatalf("WithinTx err = %v; want %v", err, simulatedCrash)
	}

	user, err := gen.New(pool).GetUserByID(ctx, uid)
	if err != nil {
		t.Fatalf("GetUserByID: %v", err)
	}
	if user.CreditBalance != 5 {
		t.Fatalf("CreditBalance after rollback = %d; want 5", user.CreditBalance)
	}
	if got := countLedgerRows(t, pool, uid, "debit"); got != 0 {
		t.Fatalf("debit ledger rows after rollback = %d; want 0", got)
	}

	var jobCount, riverCount int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM jobs WHERE id = $1", uuid.MustParse(jobID)).Scan(&jobCount); err != nil {
		t.Fatalf("count jobs: %v", err)
	}
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM river_job WHERE kind = 'roast_improve'").Scan(&riverCount); err != nil {
		t.Fatalf("count river_job: %v", err)
	}
	if jobCount != 0 || riverCount != 0 {
		t.Fatalf("jobs=%d river_job=%d after rollback; want 0, 0", jobCount, riverCount)
	}
}

func TestLifecycle_SoftDeleteRestoreAndRiverCleanupWorker(t *testing.T) {
	pool, _ := setupTestPostgres(t)
	store, logger := setupStoreAndRiver(t, pool, &stubLLMProvider{})
	ctx := context.Background()
	q := gen.New(pool)

	uid, rid := seedUserAndResume(t, pool, 5)
	userRow, err := q.GetUserByID(ctx, uid)
	if err != nil {
		t.Fatalf("GetUserByID: %v", err)
	}

	// Seed session, job, interview, idempotency key, and grant ledger row.
	tokenHash := []byte("lifecycle-session-hash")
	if _, err := q.CreateSession(ctx, gen.CreateSessionParams{
		TokenHash:  tokenHash,
		UserID:     uid,
		ExpiresAt:  time.Now().UTC().Add(24 * time.Hour),
		LastSeenAt: time.Now().UTC(),
	}); err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	if _, err := q.CreateJob(ctx, gen.CreateJobParams{
		ID:         uuid.New(),
		UserID:     uid,
		ResumeID:   rid,
		ActionType: "roast",
		Status:     "PENDING",
	}); err != nil {
		t.Fatalf("CreateJob: %v", err)
	}
	if _, err := q.CreateInterview(ctx, gen.CreateInterviewParams{
		ID:              uuid.New(),
		UserID:          uid,
		ResumeID:        rid,
		LivekitRoomName: "room-" + uuid.NewString(),
		Status:          "CREATED",
	}); err != nil {
		t.Fatalf("CreateInterview: %v", err)
	}
	if _, err := q.InsertIdempotencyKey(ctx, gen.InsertIdempotencyKeyParams{
		UserID:      uid,
		Key:         "lifecycle-idem-key",
		RequestHash: "hash",
	}); err != nil {
		t.Fatalf("InsertIdempotencyKey: %v", err)
	}
	if _, err := q.InsertCreditLedger(ctx, gen.InsertCreditLedgerParams{
		ID:          uuid.New(),
		UserID:      uuid.NullUUID{UUID: uid, Valid: true},
		Delta:       5,
		Kind:        "grant",
		ReferenceID: uid,
		Note:        "initial signup grant",
	}); err != nil {
		t.Fatalf("InsertCreditLedger: %v", err)
	}

	// 1. Soft-delete user atomically.
	if err := store.DeleteUser(ctx, uid.String()); err != nil {
		t.Fatalf("DeleteUser: %v", err)
	}
	if _, err := store.GetUserByEmail(ctx, userRow.Email); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("GetUserByEmail after soft-delete = %v; want ErrNotFound", err)
	}
	if _, _, err := store.GetSessionWithUser(ctx, tokenHash); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("GetSessionWithUser after soft-delete = %v; want ErrUnauthorized", err)
	}

	// 2. Restore within 30 days sets credit_balance = 0 (no fresh StartingCredits).
	if err := store.WithinTx(ctx, func(tx domain.Tx) error {
		existing, err := tx.GetUserByEmailIncludingDeletedForUpdate(ctx, userRow.Email)
		if err != nil {
			return err
		}
		if existing.DeletedAt == nil || existing.CreditBalance != 0 {
			t.Fatalf("soft-deleted user = %+v; want DeletedAt!=nil, CreditBalance=0", existing)
		}
		restored, err := tx.RestoreSoftDeletedUser(ctx, existing.ID, "argon2id$re-signup")
		if err != nil {
			return err
		}
		if restored.DeletedAt != nil || restored.CreditBalance != 0 {
			t.Fatalf("restored user = %+v; want DeletedAt=nil, CreditBalance=0", restored)
		}
		return nil
	}); err != nil {
		t.Fatalf("WithinTx restore: %v", err)
	}

	// 3. Daily CleanupDeletedUsersWorker permanently hard-deletes >=30-day soft-deleted users
	// without touching active or <30-day soft-deleted rows.
	activeID := uid
	recentDeletedID, _ := seedUserAndResume(t, pool, 0)
	expiredDeletedID, expiredResumeID := seedUserAndResume(t, pool, 0)

	if _, err := pool.Exec(ctx, "UPDATE users SET deleted_at = now() - interval '29 days', password_hash = '' WHERE id = $1", recentDeletedID); err != nil {
		t.Fatalf("backdate recent soft-delete: %v", err)
	}
	if _, err := pool.Exec(ctx, "UPDATE users SET deleted_at = now() - interval '31 days', password_hash = '' WHERE id = $1", expiredDeletedID); err != nil {
		t.Fatalf("backdate expired soft-delete: %v", err)
	}

	cleanupWorker := queue.NewCleanupDeletedUsersWorker(store.Queries(), logger)
	if err := cleanupWorker.Work(ctx, &river.Job[queue.CleanupDeletedUsersArgs]{
		JobRow: &rivertype.JobRow{Attempt: 1, MaxAttempts: 3},
		Args:   queue.CleanupDeletedUsersArgs{},
	}); err != nil {
		t.Fatalf("CleanupDeletedUsersWorker.Work: %v", err)
	}

	var activeExists, recentExists, expiredExists, expiredResumeExists bool
	_ = pool.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM users WHERE id = $1)", activeID).Scan(&activeExists)
	_ = pool.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM users WHERE id = $1)", recentDeletedID).Scan(&recentExists)
	_ = pool.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM users WHERE id = $1)", expiredDeletedID).Scan(&expiredExists)
	_ = pool.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM resumes WHERE id = $1)", expiredResumeID).Scan(&expiredResumeExists)

	if !activeExists || !recentExists || expiredExists || expiredResumeExists {
		t.Fatalf("post-cleanup existence: active=%v recent=%v expired=%v expiredResume=%v; want true, true, false, false",
			activeExists, recentExists, expiredExists, expiredResumeExists)
	}
}

package queue

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"

	"github.com/bow/intraview/apps/api/internal/application"
	"github.com/bow/intraview/apps/api/internal/domain"
	"github.com/bow/intraview/apps/api/internal/infrastructure/postgres/gen"
)

const (
	llmCacheTTL         = 24 * time.Hour
	llmCachePromptVer   = "v1"
	llmCacheSchemaVer   = "v1"
)

func extractTraceContext(ctx context.Context, traceparent string) context.Context {
	if traceparent == "" {
		return ctx
	}
	return otel.GetTextMapPropagator().Extract(ctx, propagation.MapCarrier{
		"traceparent": traceparent,
	})
}

func computeLLMCacheKey(userID, resumeText, action, modelName string) string {
	normalized := strings.Join(strings.Fields(strings.TrimSpace(resumeText)), " ")
	h := sha256.New()
	h.Write([]byte(userID))
	h.Write([]byte("|"))
	h.Write([]byte(normalized))
	h.Write([]byte("|"))
	h.Write([]byte(action))
	h.Write([]byte("|"))
	h.Write([]byte(modelName))
	h.Write([]byte("|"))
	h.Write([]byte(llmCachePromptVer))
	h.Write([]byte("|"))
	h.Write([]byte(llmCacheSchemaVer))
	return hex.EncodeToString(h.Sum(nil))
}

// RoastImproveWorker processes async resume roast and improve LLM jobs.
type RoastImproveWorker struct {
	river.WorkerDefaults[RoastImproveArgs]
	store  domain.Store
	q      *gen.Queries
	llm    domain.LLMProvider
	logger *slog.Logger
}

func NewRoastImproveWorker(store domain.Store, q *gen.Queries, llm domain.LLMProvider, logger *slog.Logger) *RoastImproveWorker {
	return &RoastImproveWorker{store: store, q: q, llm: llm, logger: logger}
}

func (w *RoastImproveWorker) Timeout(*river.Job[RoastImproveArgs]) time.Duration {
	return 2 * time.Minute
}

func (w *RoastImproveWorker) Work(ctx context.Context, job *river.Job[RoastImproveArgs]) error {
	ctx = extractTraceContext(ctx, job.Args.Traceparent)
	jobUUID, err := uuid.Parse(job.Args.JobID)
	if err != nil {
		return fmt.Errorf("invalid job id: %w", err)
	}

	dbJob, err := w.q.GetJobByIDInternal(ctx, jobUUID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	}
	if domain.JobStatus(dbJob.Status).IsTerminal() {
		return nil
	}

	if _, err := w.q.SetJobProcessing(ctx, jobUUID); err != nil {
		return err
	}

	resume, err := w.store.GetResumeByID(ctx, job.Args.ResumeID, job.Args.UserID)
	if err != nil {
		return w.handleFailure(ctx, job, err)
	}

	userUUID, err := uuid.Parse(job.Args.UserID)
	if err != nil {
		return fmt.Errorf("invalid user id: %w", err)
	}

	modelHint := "default"
	if mp, ok := w.llm.(interface{ PrimaryModel() string }); ok && mp.PrimaryModel() != "" {
		modelHint = mp.PrimaryModel()
	}

	cacheKey := computeLLMCacheKey(job.Args.UserID, resume.ExtractedText, job.Args.Action, modelHint)
	if cached, err := w.q.GetLLMCache(ctx, gen.GetLLMCacheParams{
		CacheKey: cacheKey,
		UserID:   userUUID,
	}); err == nil {
		rows, err := w.q.CompleteJob(ctx, gen.CompleteJobParams{
			ID:            jobUUID,
			ModelUsed:     "cache",
			ResultPayload: cached.Result,
		})
		if err != nil {
			return err
		}
		if rows == 0 {
			return nil
		}
		w.logger.InfoContext(ctx, "job completed from cache",
			"job_id", job.Args.JobID,
			"user_id", job.Args.UserID,
			"action", job.Args.Action,
			"cache_hit", true,
		)
		return nil
	}

	var (
		payload   []byte
		modelUsed string
	)
	switch domain.ActionType(job.Args.Action) {
	case domain.ActionRoast:
		res, model, llmErr := w.llm.RoastResume(ctx, resume.ExtractedText)
		if llmErr != nil {
			return w.handleFailure(ctx, job, llmErr)
		}
		payload, err = json.Marshal(res)
		modelUsed = model
	case domain.ActionImprove:
		res, model, llmErr := w.llm.ImproveResume(ctx, resume.ExtractedText)
		if llmErr != nil {
			return w.handleFailure(ctx, job, llmErr)
		}
		payload, err = json.Marshal(res)
		modelUsed = model
	default:
		return w.handleFailure(ctx, job, fmt.Errorf("%w: unknown action %q", domain.ErrValidation, job.Args.Action))
	}
	if err != nil {
		return w.handleFailure(ctx, job, err)
	}

	rows, err := w.q.CompleteJob(ctx, gen.CompleteJobParams{
		ID:            jobUUID,
		ModelUsed:     modelUsed,
		ResultPayload: payload,
	})
	if err != nil {
		return err
	}
	if rows == 0 {
		return nil
	}

	// Best-effort cache write; job is already completed.
	_ = w.q.UpsertLLMCache(ctx, gen.UpsertLLMCacheParams{
		CacheKey:  cacheKey,
		UserID:    userUUID,
		Result:    payload,
		ExpiresAt: time.Now().UTC().Add(llmCacheTTL),
	})

	w.logger.InfoContext(ctx, "job completed",
		"job_id", job.Args.JobID,
		"user_id", job.Args.UserID,
		"action", job.Args.Action,
		"model", modelUsed,
		"cache_hit", false,
	)
	return nil
}

func (w *RoastImproveWorker) handleFailure(ctx context.Context, job *river.Job[RoastImproveArgs], cause error) error {
	// Only refund on the final attempt so a retried job cannot refund and then succeed.
	if job.Attempt < job.MaxAttempts {
		w.logger.WarnContext(ctx, "job attempt failed, will retry without refund",
			"job_id", job.Args.JobID,
			"user_id", job.Args.UserID,
			"attempt", job.Attempt,
			"max_attempts", job.MaxAttempts,
			"error", cause.Error(),
		)
		return cause
	}

	cost, err := domain.CreditCost(domain.ActionType(job.Args.Action))
	if err != nil {
		cost = 1
	}

	txErr := w.store.WithinTx(ctx, func(tx domain.Tx) error {
		moved, err := tx.FailJob(ctx, job.Args.JobID, cause.Error())
		if err != nil || !moved {
			return err
		}
		_, err = application.RefundTx(ctx, tx, job.Args.JobID, job.Args.UserID, cost, fmt.Sprintf("refund failed %s job", job.Args.Action))
		return err
	})
	if txErr != nil {
		w.logger.ErrorContext(ctx, "failed to mark job failed and refund",
			"job_id", job.Args.JobID,
			"user_id", job.Args.UserID,
			"error", txErr.Error(),
		)
		return txErr
	}

	w.logger.ErrorContext(ctx, "job failed permanently and refunded",
		"job_id", job.Args.JobID,
		"user_id", job.Args.UserID,
		"action", job.Args.Action,
		"error", cause.Error(),
	)
	return cause
}

// InterviewWatchdogWorker refunds interviews that never reached LIVE within 90s.
type InterviewWatchdogWorker struct {
	river.WorkerDefaults[InterviewWatchdogArgs]
	store  domain.Store
	q      *gen.Queries
	logger *slog.Logger
}

func NewInterviewWatchdogWorker(store domain.Store, q *gen.Queries, logger *slog.Logger) *InterviewWatchdogWorker {
	return &InterviewWatchdogWorker{store: store, q: q, logger: logger}
}

func (w *InterviewWatchdogWorker) Work(ctx context.Context, job *river.Job[InterviewWatchdogArgs]) error {
	ctx = extractTraceContext(ctx, job.Args.Traceparent)
	if _, err := uuid.Parse(job.Args.InterviewID); err != nil {
		return fmt.Errorf("invalid interview id: %w", err)
	}

	cost, err := domain.CreditCost(domain.ActionInterview)
	if err != nil {
		cost = 3
	}

	return w.store.WithinTx(ctx, func(tx domain.Tx) error {
		iv, moved, err := tx.ExpireUnstartedInterview(ctx, job.Args.InterviewID)
		if err != nil || !moved {
			return err
		}
		_, movedRefund, err := tx.TransitionInterviewStatus(ctx, job.Args.InterviewID, domain.InterviewFailedNoWorker, domain.InterviewRefunded)
		if err != nil || !movedRefund {
			return err
		}
		_, err = application.RefundTx(ctx, tx, job.Args.InterviewID, iv.UserID, cost, "interview worker did not join in time")
		if err == nil {
			w.logger.InfoContext(ctx, "interview watchdog refunded",
				"interview_id", job.Args.InterviewID,
				"user_id", iv.UserID,
			)
		}
		return err
	})
}

// InterviewReaperWorker moves stranded LIVE interviews to FINALIZING after max duration + grace.
type InterviewReaperWorker struct {
	river.WorkerDefaults[InterviewReaperArgs]
	store  domain.Store
	q      *gen.Queries
	logger *slog.Logger
}

func NewInterviewReaperWorker(store domain.Store, q *gen.Queries, logger *slog.Logger) *InterviewReaperWorker {
	return &InterviewReaperWorker{store: store, q: q, logger: logger}
}

func (w *InterviewReaperWorker) Work(ctx context.Context, job *river.Job[InterviewReaperArgs]) error {
	ctx = extractTraceContext(ctx, job.Args.Traceparent)
	if _, err := uuid.Parse(job.Args.InterviewID); err != nil {
		return fmt.Errorf("invalid interview id: %w", err)
	}

	// Handle both LIVE interviews (move to FINALIZING + enqueue) and unstarted interviews
	// that remained in CREATED/WAITING_FOR_WORKER after watchdog retries were exhausted.
	return w.store.WithinTx(ctx, func(tx domain.Tx) error {
		if iv, moved, err := tx.MoveLiveToFinalizing(ctx, job.Args.InterviewID); err != nil {
			return err
		} else if moved {
			if err := tx.EnqueueFinalizeInterview(ctx, job.Args.InterviewID, job.Args.Traceparent); err != nil {
				return err
			}
			w.logger.InfoContext(ctx, "interview reaper moved LIVE to FINALIZING",
				"interview_id", job.Args.InterviewID,
				"user_id", iv.UserID,
			)
			return nil
		}

		iv, expired, err := tx.ExpireUnstartedInterview(ctx, job.Args.InterviewID)
		if err != nil || !expired {
			return err
		}
		_, movedRefund, err := tx.TransitionInterviewStatus(ctx, job.Args.InterviewID, domain.InterviewFailedNoWorker, domain.InterviewRefunded)
		if err != nil || !movedRefund {
			return err
		}
		cost, err := domain.CreditCost(domain.ActionInterview)
		if err != nil {
			cost = 3
		}
		if _, err := application.RefundTx(ctx, tx, job.Args.InterviewID, iv.UserID, cost, "interview reaper expired unstarted interview"); err != nil {
			return err
		}
		w.logger.InfoContext(ctx, "interview reaper refunded unstarted interview",
			"interview_id", job.Args.InterviewID,
			"user_id", iv.UserID,
		)
		return nil
	})
}

// FinalizeInterviewWorker scores interviews with >=1 answer or refunds zero-answer disconnects.
type FinalizeInterviewWorker struct {
	river.WorkerDefaults[FinalizeInterviewArgs]
	store  domain.Store
	q      *gen.Queries
	llm    domain.LLMProvider
	logger *slog.Logger
}

func NewFinalizeInterviewWorker(store domain.Store, q *gen.Queries, llm domain.LLMProvider, logger *slog.Logger) *FinalizeInterviewWorker {
	return &FinalizeInterviewWorker{store: store, q: q, llm: llm, logger: logger}
}

func (w *FinalizeInterviewWorker) Work(ctx context.Context, job *river.Job[FinalizeInterviewArgs]) error {
	ctx = extractTraceContext(ctx, job.Args.Traceparent)
	interviewUUID, err := uuid.Parse(job.Args.InterviewID)
	if err != nil {
		return fmt.Errorf("invalid interview id: %w", err)
	}

	iv, err := w.q.GetInterviewByIDInternal(ctx, interviewUUID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	}
	if domain.InterviewStatus(iv.Status) != domain.InterviewFinalizing {
		return nil
	}

	if domain.EvaluateInterviewOutcome(int(iv.AnswerCount)) == domain.InterviewAbandonedDisconn {
		return w.abandonAndRefund(ctx, iv, "interview ended with zero answers")
	}

	var turns []domain.TranscriptTurn
	if len(iv.Transcript) > 0 {
		if err := json.Unmarshal(iv.Transcript, &turns); err != nil {
			w.logger.WarnContext(ctx, "failed to unmarshal transcript, refunding",
				"interview_id", job.Args.InterviewID,
				"user_id", iv.UserID.String(),
			)
			return w.abandonAndRefund(ctx, iv, "corrupt interview transcript")
		}
	}

	resumeText := ""
	if resume, err := w.store.GetResumeByID(ctx, iv.ResumeID.String(), iv.UserID.String()); err == nil {
		resumeText = resume.ExtractedText
	}

	eval, err := w.llm.ScoreInterview(ctx, resumeText, turns)
	if err != nil {
		if job.Attempt < job.MaxAttempts {
			return err
		}
		// Final attempt failed: refund rather than leaving interview stranded in FINALIZING.
		return w.abandonAndRefund(ctx, iv, "interview scoring failed")
	}

	scoresBytes, err := json.Marshal(eval)
	if err != nil {
		return err
	}

	return w.store.WithinTx(ctx, func(tx domain.Tx) error {
		_, moved, err := tx.FinalizeInterviewCompleted(ctx, job.Args.InterviewID, scoresBytes)
		if err == nil && moved {
			w.logger.InfoContext(ctx, "interview finalized as COMPLETED",
				"interview_id", job.Args.InterviewID,
				"user_id", iv.UserID.String(),
			)
		}
		return err
	})
}

func (w *FinalizeInterviewWorker) abandonAndRefund(ctx context.Context, iv gen.Interview, note string) error {
	cost, err := domain.CreditCost(domain.ActionInterview)
	if err != nil {
		cost = 3
	}
	return w.store.WithinTx(ctx, func(tx domain.Tx) error {
		_, moved, err := tx.FinalizeInterviewAbandoned(ctx, iv.ID.String())
		if err != nil || !moved {
			return err
		}
		_, movedRefund, err := tx.TransitionInterviewStatus(ctx, iv.ID.String(), domain.InterviewAbandonedDisconn, domain.InterviewRefunded)
		if err != nil || !movedRefund {
			return err
		}
		_, err = application.RefundTx(ctx, tx, iv.ID.String(), iv.UserID.String(), cost, note)
		if err == nil {
			w.logger.InfoContext(ctx, "interview finalized as ABANDONED_DISCONNECT and refunded",
				"interview_id", iv.ID.String(),
				"user_id", iv.UserID.String(),
			)
		}
		return err
	})
}

// CleanupSessionsWorker deletes expired sessions.
type CleanupSessionsWorker struct {
	river.WorkerDefaults[CleanupSessionsArgs]
	q      *gen.Queries
	logger *slog.Logger
}

func NewCleanupSessionsWorker(q *gen.Queries, logger *slog.Logger) *CleanupSessionsWorker {
	return &CleanupSessionsWorker{q: q, logger: logger}
}

func (w *CleanupSessionsWorker) Work(ctx context.Context, _ *river.Job[CleanupSessionsArgs]) error {
	n, err := w.q.DeleteExpiredSessions(ctx)
	if err != nil {
		return err
	}
	if n > 0 {
		w.logger.InfoContext(ctx, "cleaned up expired sessions", "deleted", n)
	}
	return nil
}

// CleanupIdempotencyWorker deletes idempotency keys older than 24 hours.
type CleanupIdempotencyWorker struct {
	river.WorkerDefaults[CleanupIdempotencyArgs]
	q      *gen.Queries
	logger *slog.Logger
}

func NewCleanupIdempotencyWorker(q *gen.Queries, logger *slog.Logger) *CleanupIdempotencyWorker {
	return &CleanupIdempotencyWorker{q: q, logger: logger}
}

func (w *CleanupIdempotencyWorker) Work(ctx context.Context, _ *river.Job[CleanupIdempotencyArgs]) error {
	n, err := w.q.DeleteExpiredIdempotencyKeys(ctx, time.Now().UTC().Add(-24*time.Hour))
	if err != nil {
		return err
	}
	if n > 0 {
		w.logger.InfoContext(ctx, "cleaned up expired idempotency keys", "deleted", n)
	}
	return nil
}

// CleanupResumesWorker deletes expired resumes (7-day retention).
type CleanupResumesWorker struct {
	river.WorkerDefaults[CleanupResumesArgs]
	q      *gen.Queries
	logger *slog.Logger
}

func NewCleanupResumesWorker(q *gen.Queries, logger *slog.Logger) *CleanupResumesWorker {
	return &CleanupResumesWorker{q: q, logger: logger}
}

func (w *CleanupResumesWorker) Work(ctx context.Context, _ *river.Job[CleanupResumesArgs]) error {
	n, err := w.q.DeleteExpiredResumes(ctx)
	if err != nil {
		return err
	}
	if n > 0 {
		w.logger.InfoContext(ctx, "cleaned up expired resumes", "deleted", n)
	}
	return nil
}

// CleanupLLMCacheWorker deletes expired llm_cache rows.
type CleanupLLMCacheWorker struct {
	river.WorkerDefaults[CleanupLLMCacheArgs]
	q      *gen.Queries
	logger *slog.Logger
}

func NewCleanupLLMCacheWorker(q *gen.Queries, logger *slog.Logger) *CleanupLLMCacheWorker {
	return &CleanupLLMCacheWorker{q: q, logger: logger}
}

func (w *CleanupLLMCacheWorker) Work(ctx context.Context, _ *river.Job[CleanupLLMCacheArgs]) error {
	n, err := w.q.DeleteExpiredLLMCache(ctx)
	if err != nil {
		return err
	}
	if n > 0 {
		w.logger.InfoContext(ctx, "cleaned up expired llm_cache", "deleted", n)
	}
	return nil
}

// CleanupDeletedUsersWorker permanently hard-deletes soft-deleted users past the 30-day retention period.
type CleanupDeletedUsersWorker struct {
	river.WorkerDefaults[CleanupDeletedUsersArgs]
	q      *gen.Queries
	logger *slog.Logger
}

func NewCleanupDeletedUsersWorker(q *gen.Queries, logger *slog.Logger) *CleanupDeletedUsersWorker {
	return &CleanupDeletedUsersWorker{q: q, logger: logger}
}

func (w *CleanupDeletedUsersWorker) Work(ctx context.Context, _ *river.Job[CleanupDeletedUsersArgs]) error {
	n, err := w.q.HardDeleteExpiredUsers(ctx)
	if err != nil {
		return err
	}
	if n > 0 && w.logger != nil {
		w.logger.InfoContext(ctx, "cleaned up expired soft-deleted users", "deleted", n)
	}
	return nil
}

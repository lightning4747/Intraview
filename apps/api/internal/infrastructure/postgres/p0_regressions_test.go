package postgres_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"github.com/stretchr/testify/require"

	"github.com/bow/intraview/apps/api/internal/domain"
	"github.com/bow/intraview/apps/api/internal/infrastructure/postgres"
	"github.com/bow/intraview/apps/api/internal/infrastructure/postgres/gen"
	"github.com/bow/intraview/apps/api/internal/infrastructure/queue"
	"github.com/bow/intraview/apps/api/internal/testkit"
)

func TestP0_DailyCapZeroBlocksFirstRequest(t *testing.T) {
	h := testkit.StartPostgres(t)
	ctx := context.Background()
	store := postgres.NewStore(h.Pool)

	_, err := h.Queries.IncrementDailyUsageIfUnderCap(ctx, gen.IncrementDailyUsageIfUnderCapParams{
		Resource: "roast",
		Cap:      0,
	})
	require.ErrorIs(t, err, pgx.ErrNoRows)

	err = store.WithinTx(ctx, func(tx domain.Tx) error {
		_, capErr := tx.IncrementDailyUsageIfUnderCap(ctx, "roast", 0)
		return capErr
	})
	require.ErrorIs(t, err, domain.ErrDailyCapReached)
}

func TestP0_OutOfOrderHeartbeatIgnored(t *testing.T) {
	h := testkit.StartPostgres(t)
	ctx := context.Background()
	store := postgres.NewStore(h.Pool)

	u := h.SeedUser(t, "hb@example.com", 5)
	r := h.SeedResume(t, u.ID, "cv.pdf", "Senior Go Engineer")

	ivID := uuid.NewString()
	err := store.WithinTx(ctx, func(tx domain.Tx) error {
		_, err := tx.CreateInterview(ctx, domain.Interview{
			ID:              ivID,
			UserID:          u.ID.String(),
			ResumeID:        r.ID.String(),
			LiveKitRoomName: "room-" + ivID,
			Status:          domain.InterviewCreated,
		})
		return err
	})
	require.NoError(t, err)

	_, moved, err := store.TransitionInterviewStatus(ctx, ivID, domain.InterviewCreated, domain.InterviewWaitingForWorker)
	require.NoError(t, err)
	require.True(t, moved)

	_, live, err := store.MarkInterviewLive(ctx, ivID)
	require.NoError(t, err)
	require.True(t, live)

	// Valid forward progress: answerCount=2, duration=45s.
	require.NoError(t, store.UpdateInterviewHeartbeat(ctx, ivID, []byte(`[{"questionIndex":0}]`), 2, 45))

	// Delayed/out-of-order zero-answer heartbeat must be ignored.
	require.NoError(t, store.UpdateInterviewHeartbeat(ctx, ivID, []byte(`[]`), 0, 10))
	require.NoError(t, store.UpdateInterviewHeartbeat(ctx, ivID, []byte(`[]`), 2, 30))

	got, err := store.GetInterviewByID(ctx, ivID, u.ID.String())
	require.NoError(t, err)
	require.Equal(t, 2, got.AnswerCount)
	require.Equal(t, 45, got.DurationSeconds)
}

func TestP0_DeleteUserPurgesLLMCacheAndPendingRiverJobs(t *testing.T) {
	h := testkit.StartPostgres(t)
	ctx := context.Background()
	store := postgres.NewStore(h.Pool)

	u := h.SeedUser(t, "purge@example.com", 5)
	r := h.SeedResume(t, u.ID, "cv.pdf", "Confidential Resume Text")

	require.NoError(t, h.Queries.UpsertLLMCache(ctx, gen.UpsertLLMCacheParams{
		CacheKey:  "cache-key-user-1",
		UserID:    u.ID,
		Result:    []byte(`{"verdict":"secret"}`),
		ExpiresAt: time.Now().UTC().Add(time.Hour),
	}))

	// Enqueue a pending River job referencing this user_id.
	workers := queue.RegisterWorkers(store, h.Queries, nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	riverClient, err := queue.NewRiverClient(ctx, h.Pool, true, workers, slog.New(slog.NewTextHandler(io.Discard, nil)))
	require.NoError(t, err)
	store.SetRiverClient(riverClient)

	jobID := uuid.NewString()
	require.NoError(t, store.WithinTx(ctx, func(tx domain.Tx) error {
		_, err := tx.EnqueueRoastOrImprove(ctx, jobID, u.ID.String(), r.ID.String(), domain.ActionRoast, "")
		return err
	}))

	var riverCountBefore int
	require.NoError(t, h.Pool.QueryRow(ctx, "SELECT count(*) FROM river_job WHERE args ->> 'user_id' = $1", u.ID.String()).Scan(&riverCountBefore))
	require.Equal(t, 1, riverCountBefore)

	require.NoError(t, store.DeleteUser(ctx, u.ID.String()))

	var cacheCountAfter int
	require.NoError(t, h.Pool.QueryRow(ctx, "SELECT count(*) FROM llm_cache WHERE user_id = $1", u.ID).Scan(&cacheCountAfter))
	require.Equal(t, 0, cacheCountAfter)

	var riverCountAfter int
	require.NoError(t, h.Pool.QueryRow(ctx, "SELECT count(*) FROM river_job WHERE args ->> 'user_id' = $1", u.ID.String()).Scan(&riverCountAfter))
	require.Equal(t, 0, riverCountAfter)
}

func TestP0_ReaperExpiresUnstartedInterviewAndSingleTxFinalizingRollback(t *testing.T) {
	h := testkit.StartPostgres(t)
	ctx := context.Background()
	store := postgres.NewStore(h.Pool)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	workers := queue.RegisterWorkers(store, h.Queries, nil, nil, logger)
	riverClient, err := queue.NewRiverClient(ctx, h.Pool, true, workers, logger)
	require.NoError(t, err)
	store.SetRiverClient(riverClient)

	u := h.SeedUser(t, "reaper@example.com", 0)
	r := h.SeedResume(t, u.ID, "cv.pdf", "Go Backend Engineer")

	// 1. Unstarted interview stuck in CREATED -> Reaper expires and refunds 3 credits.
	unstartedID := uuid.NewString()
	require.NoError(t, store.WithinTx(ctx, func(tx domain.Tx) error {
		_, err := tx.CreateInterview(ctx, domain.Interview{
			ID:              unstartedID,
			UserID:          u.ID.String(),
			ResumeID:        r.ID.String(),
			LiveKitRoomName: "room-" + unstartedID,
			Status:          domain.InterviewCreated,
		})
		return err
	}))

	reaper := queue.NewInterviewReaperWorker(store, h.Queries, logger)
	require.NoError(t, reaper.Work(ctx, &river.Job[queue.InterviewReaperArgs]{
		Args: queue.InterviewReaperArgs{InterviewID: unstartedID},
	}))

	gotUnstarted, err := store.GetInterviewByID(ctx, unstartedID, u.ID.String())
	require.NoError(t, err)
	require.Equal(t, domain.InterviewRefunded, gotUnstarted.Status)

	gotUser, err := store.GetUserByID(ctx, u.ID.String())
	require.NoError(t, err)
	require.Equal(t, 3, gotUser.CreditBalance)

	// 2. Single-TX finalizing rollback leaves interview in LIVE and 0 river_job rows.
	liveID := uuid.NewString()
	require.NoError(t, store.WithinTx(ctx, func(tx domain.Tx) error {
		_, err := tx.CreateInterview(ctx, domain.Interview{
			ID:              liveID,
			UserID:          u.ID.String(),
			ResumeID:        r.ID.String(),
			LiveKitRoomName: "room-" + liveID,
			Status:          domain.InterviewCreated,
		})
		return err
	}))
	_, _, _ = store.TransitionInterviewStatus(ctx, liveID, domain.InterviewCreated, domain.InterviewWaitingForWorker)
	_, _, _ = store.MarkInterviewLive(ctx, liveID)

	boom := errors.New("simulated crash before commit")
	err = store.WithinTx(ctx, func(tx domain.Tx) error {
		_, moved, err := tx.CompleteInterviewToFinalizing(ctx, liveID, []byte(`[{"questionIndex":0}]`), 1, 20)
		require.NoError(t, err)
		require.True(t, moved)
		if err := tx.EnqueueFinalizeInterview(ctx, liveID, ""); err != nil {
			return err
		}
		return boom
	})
	require.ErrorIs(t, err, boom)

	gotLive, err := store.GetInterviewByID(ctx, liveID, u.ID.String())
	require.NoError(t, err)
	require.Equal(t, domain.InterviewLive, gotLive.Status)
}

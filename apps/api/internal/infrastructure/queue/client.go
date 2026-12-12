package queue

import (
	"context"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"

	"github.com/bow/intraview/apps/api/internal/domain"
	"github.com/bow/intraview/apps/api/internal/infrastructure/postgres/gen"
)

// RegisterWorkers registers all River job and periodic cleanup workers.
func RegisterWorkers(store domain.Store, q *gen.Queries, nonVoiceLLM domain.LLMProvider, voiceLLM domain.LLMProvider, logger *slog.Logger) *river.Workers {
	workers := river.NewWorkers()
	river.AddWorker(workers, NewRoastImproveWorker(store, q, nonVoiceLLM, logger))
	river.AddWorker(workers, NewInterviewWatchdogWorker(store, q, logger))
	river.AddWorker(workers, NewInterviewReaperWorker(store, q, logger))
	river.AddWorker(workers, NewFinalizeInterviewWorker(store, q, voiceLLM, logger))
	river.AddWorker(workers, NewCleanupSessionsWorker(q, logger))
	river.AddWorker(workers, NewCleanupIdempotencyWorker(q, logger))
	river.AddWorker(workers, NewCleanupResumesWorker(q, logger))
	river.AddWorker(workers, NewCleanupLLMCacheWorker(q, logger))
	river.AddWorker(workers, NewCleanupDeletedUsersWorker(q, logger))
	return workers
}

// NewRiverClient creates an in-process River client backed by pgxpool.
// When directURL is false (e.g. a PgBouncer/pooled Neon URL), River falls back
// to polling every 5s instead of relying on LISTEN/NOTIFY.
func NewRiverClient(
	_ context.Context,
	pool *pgxpool.Pool,
	directURL bool,
	workers *river.Workers,
	logger *slog.Logger,
) (*river.Client[pgx.Tx], error) {
	periodicJobs := []*river.PeriodicJob{
		river.NewPeriodicJob(
			river.PeriodicInterval(1*time.Hour),
			func() (river.JobArgs, *river.InsertOpts) {
				return CleanupSessionsArgs{}, nil
			},
			&river.PeriodicJobOpts{RunOnStart: false},
		),
		river.NewPeriodicJob(
			river.PeriodicInterval(1*time.Hour),
			func() (river.JobArgs, *river.InsertOpts) {
				return CleanupIdempotencyArgs{}, nil
			},
			&river.PeriodicJobOpts{RunOnStart: false},
		),
		river.NewPeriodicJob(
			river.PeriodicInterval(6*time.Hour),
			func() (river.JobArgs, *river.InsertOpts) {
				return CleanupResumesArgs{}, nil
			},
			&river.PeriodicJobOpts{RunOnStart: false},
		),
		river.NewPeriodicJob(
			river.PeriodicInterval(1*time.Hour),
			func() (river.JobArgs, *river.InsertOpts) {
				return CleanupLLMCacheArgs{}, nil
			},
			&river.PeriodicJobOpts{RunOnStart: false},
		),
		river.NewPeriodicJob(
			river.PeriodicInterval(24*time.Hour),
			func() (river.JobArgs, *river.InsertOpts) {
				return CleanupDeletedUsersArgs{}, nil
			},
			&river.PeriodicJobOpts{RunOnStart: false},
		),
	}

	cfg := &river.Config{
		Logger: logger,
		Queues: map[string]river.QueueConfig{
			river.QueueDefault: {MaxWorkers: 5},
		},
		Workers:      workers,
		PeriodicJobs: periodicJobs,
	}
	if !directURL {
		cfg.FetchPollInterval = 5 * time.Second
		if logger != nil {
			logger.Warn("database configured as pooled; River using 5s poll fallback instead of LISTEN/NOTIFY")
		}
	}

	return river.NewClient(riverpgxv5.New(pool), cfg)
}

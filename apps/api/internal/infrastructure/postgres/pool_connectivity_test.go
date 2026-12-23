package postgres_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/bow/intraview/apps/api/internal/domain"
	"github.com/bow/intraview/apps/api/internal/infrastructure/postgres"
	"github.com/bow/intraview/apps/api/internal/testkit"
)

func TestNewPool_ConnectionAliveSchemaAndDataPersistence(t *testing.T) {
	h := testkit.StartPostgres(t)
	ctx := context.Background()

	pool, err := postgres.NewPool(ctx, h.ConnString)
	require.NoError(t, err)
	defer pool.Close()

	require.Equal(t, int32(8), pool.Config().MaxConns)

	store := postgres.NewStore(pool)
	require.NoError(t, store.Ping(ctx))

	// Verify all required schema tables exist after migrations.
	expectedTables := []string{
		"users",
		"sessions",
		"credit_ledger",
		"idempotency_keys",
		"daily_usage",
		"llm_cache",
		"resumes",
		"jobs",
		"interviews",
		"river_job",
	}
	for _, tbl := range expectedTables {
		var exists bool
		err := pool.QueryRow(ctx,
			"SELECT EXISTS (SELECT 1 FROM information_schema.tables WHERE table_schema = 'public' AND table_name = $1)",
			tbl,
		).Scan(&exists)
		require.NoError(t, err)
		require.True(t, exists, "expected table %q to exist", tbl)
	}

	// Record user, credit grant, resume, credit debit, and job, then read them back.
	userID := uuid.NewString()
	resumeID := uuid.NewString()
	jobID := uuid.NewString()

	err = store.WithinTx(ctx, func(tx domain.Tx) error {
		if _, err := tx.CreateUser(ctx, domain.User{
			ID:            userID,
			Email:         "neon-smoke@example.com",
			PasswordHash:  "hashed-pw",
			CreditBalance: 5,
		}); err != nil {
			return err
		}
		inserted, err := tx.InsertCreditLedger(ctx, uuid.NewString(), &userID, 5, domain.LedgerKindGrant, uuid.NewString(), "signup grant")
		if err != nil || !inserted {
			return err
		}
		return nil
	})
	require.NoError(t, err)

	now := time.Now().UTC()
	_, err = store.CreateResume(ctx, domain.Resume{
		ID:            resumeID,
		UserID:        userID,
		Title:         "smoke.pdf",
		ExtractedText: "Senior Go and Postgres Engineer",
		ContentSHA256: "sha256-smoke",
		ExpiresAt:     now.Add(7 * 24 * time.Hour),
	})
	require.NoError(t, err)

	err = store.WithinTx(ctx, func(tx domain.Tx) error {
		bal, err := tx.DebitUserCredits(ctx, userID, 1)
		if err != nil {
			return err
		}
		require.Equal(t, 4, bal)
		inserted, err := tx.InsertCreditLedger(ctx, uuid.NewString(), &userID, -1, domain.LedgerKindDebit, jobID, "roast job")
		if err != nil || !inserted {
			return err
		}
		_, err = tx.CreateJob(ctx, domain.Job{
			ID:         jobID,
			UserID:     userID,
			ResumeID:   resumeID,
			ActionType: domain.ActionRoast,
			Status:     domain.JobStatusPending,
		})
		return err
	})
	require.NoError(t, err)

	// Confirm persisted state across independent reads.
	gotUser, err := store.GetUserByID(ctx, userID)
	require.NoError(t, err)
	require.Equal(t, 4, gotUser.CreditBalance)

	gotResume, err := store.GetResumeByID(ctx, resumeID, userID)
	require.NoError(t, err)
	require.Equal(t, "smoke.pdf", gotResume.Title)

	gotJob, err := store.GetJobByID(ctx, jobID, userID)
	require.NoError(t, err)
	require.Equal(t, domain.JobStatusPending, gotJob.Status)

	var ledgerCount int
	require.NoError(t, pool.QueryRow(ctx, "SELECT count(*) FROM credit_ledger WHERE user_id = $1", userID).Scan(&ledgerCount))
	require.Equal(t, 2, ledgerCount)
}

func TestNewPool_FailsOnInvalidOrCanceledConnection(t *testing.T) {
	t.Parallel()

	_, err := postgres.NewPool(context.Background(), "not-a-valid-postgres-dsn")
	require.Error(t, err)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = postgres.NewPool(ctx, "postgres://user:pass@127.0.0.1:1/nonexistent?sslmode=disable")
	require.Error(t, err)
}

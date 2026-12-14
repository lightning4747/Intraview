package queue

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/riverqueue/river"
	"github.com/stretchr/testify/require"

	"github.com/bow/intraview/apps/api/internal/domain"
	"github.com/bow/intraview/apps/api/internal/infrastructure/postgres/gen"
)

type stubDBTX struct {
	execFunc func(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

func (s *stubDBTX) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	if s.execFunc != nil {
		return s.execFunc(ctx, sql, args...)
	}
	return pgconn.NewCommandTag("DELETE 0"), nil
}

func (s *stubDBTX) Query(context.Context, string, ...any) (pgx.Rows, error) {
	return nil, errors.New("not implemented")
}

func (s *stubDBTX) QueryRow(context.Context, string, ...any) pgx.Row {
	return nil
}

type noopLLMProvider struct{}

func (noopLLMProvider) RoastResume(context.Context, string) (domain.RoastResult, string, error) {
	return domain.RoastResult{}, "", nil
}

func (noopLLMProvider) ImproveResume(context.Context, string) (domain.ImproveResult, string, error) {
	return domain.ImproveResult{}, "", nil
}

func (noopLLMProvider) GenerateInterviewQuestions(context.Context, string, string, int) ([]domain.LiveKitQuestion, error) {
	return nil, nil
}

func (noopLLMProvider) ScoreInterview(context.Context, string, []domain.TranscriptTurn) (domain.InterviewEvaluation, error) {
	return domain.InterviewEvaluation{}, nil
}

func TestComputeLLMCacheKey_NormalizesWhitespaceAndScopesUserAndVersion(t *testing.T) {
	key1 := computeLLMCacheKey("user-1", "  Senior   Go \n Engineer  ", "roast", "model-a")
	key2 := computeLLMCacheKey("user-1", "Senior Go Engineer", "roast", "model-a")
	require.Equal(t, key1, key2)

	sum := sha256.Sum256([]byte("user-1|Senior Go Engineer|roast|model-a|" + llmCachePromptVer + "|" + llmCacheSchemaVer))
	require.Equal(t, hex.EncodeToString(sum[:]), key1)

	improveKey := computeLLMCacheKey("user-1", "Senior Go Engineer", "improve", "model-a")
	require.NotEqual(t, key1, improveKey)

	otherUserKey := computeLLMCacheKey("user-2", "Senior Go Engineer", "roast", "model-a")
	require.NotEqual(t, key1, otherUserKey)

	otherModelKey := computeLLMCacheKey("user-1", "Senior Go Engineer", "roast", "model-b")
	require.NotEqual(t, key1, otherModelKey)
}

func TestCleanupDeletedUsersArgs_Kind(t *testing.T) {
	require.Equal(t, "cleanup_deleted_users", (CleanupDeletedUsersArgs{}).Kind())
}

func TestCleanupDeletedUsersWorker_Work(t *testing.T) {
	t.Run("deletes expired users and logs count when n > 0", func(t *testing.T) {
		var executedSQL string
		q := gen.New(&stubDBTX{
			execFunc: func(_ context.Context, sql string, _ ...any) (pgconn.CommandTag, error) {
				executedSQL = sql
				return pgconn.NewCommandTag("DELETE 4"), nil
			},
		})
		var logBuf bytes.Buffer
		logger := slog.New(slog.NewTextHandler(&logBuf, nil))
		worker := NewCleanupDeletedUsersWorker(q, logger)

		err := worker.Work(context.Background(), &river.Job[CleanupDeletedUsersArgs]{})
		require.NoError(t, err)
		require.Contains(t, executedSQL, "DELETE FROM users")
		require.Contains(t, executedSQL, "deleted_at IS NOT NULL")
		require.Contains(t, executedSQL, "30 days")
		require.Contains(t, logBuf.String(), "cleaned up expired soft-deleted users")
		require.Contains(t, logBuf.String(), "deleted=4")
	})

	t.Run("does not log when zero rows deleted", func(t *testing.T) {
		q := gen.New(&stubDBTX{
			execFunc: func(context.Context, string, ...any) (pgconn.CommandTag, error) {
				return pgconn.NewCommandTag("DELETE 0"), nil
			},
		})
		var logBuf bytes.Buffer
		logger := slog.New(slog.NewTextHandler(&logBuf, nil))
		worker := NewCleanupDeletedUsersWorker(q, logger)

		err := worker.Work(context.Background(), &river.Job[CleanupDeletedUsersArgs]{})
		require.NoError(t, err)
		require.Empty(t, logBuf.String())
	})

	t.Run("returns database error", func(t *testing.T) {
		dbErr := errors.New("connection lost")
		q := gen.New(&stubDBTX{
			execFunc: func(context.Context, string, ...any) (pgconn.CommandTag, error) {
				return pgconn.CommandTag{}, dbErr
			},
		})
		worker := NewCleanupDeletedUsersWorker(q, slog.New(slog.NewTextHandler(io.Discard, nil)))

		err := worker.Work(context.Background(), &river.Job[CleanupDeletedUsersArgs]{})
		require.ErrorIs(t, err, dbErr)
	})
}

func TestRegisterWorkers_AcceptsDistinctNonVoiceAndVoiceLLMs(t *testing.T) {
	q := gen.New(&stubDBTX{})
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	workers := RegisterWorkers(nil, q, noopLLMProvider{}, noopLLMProvider{}, logger)
	require.NotNil(t, workers)
}

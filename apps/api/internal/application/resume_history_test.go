package application_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/bow/intraview/apps/api/internal/application"
	"github.com/bow/intraview/apps/api/internal/domain"
)

type resumeHistoryMemStore struct {
	*memStore
}

func (m *resumeHistoryMemStore) ListResumesByUser(_ context.Context, userID string) ([]domain.Resume, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]domain.Resume, 0, len(m.resumes))
	for _, r := range m.resumes {
		if r.UserID == userID {
			out = append(out, r)
		}
	}
	return out, nil
}

func TestResumeService_PreservesLatestRoastAndImprove(t *testing.T) {
	t.Parallel()

	store := &resumeHistoryMemStore{memStore: newMemStore()}
	svc := application.NewResumeService(store, nil, application.DefaultConfig())
	ctx := context.Background()

	roastPayload := []byte(`{"spiceLevel":"extra","verdict":"Too vague","burnScore":8,"roasts":[{"section":"Summary","quote":"Driven","critique":"Cliché"}],"closingNote":"Add metrics."}`)
	improvePayload := []byte(`{"summary":"Sharper action verbs","suggestions":[{"section":"Experience","reason":"Impact","before":"Did work","after":"Shipped X reducing latency 40%"}]}`)
	now := time.Now().UTC()

	rWithHistory := domain.Resume{
		ID:            "res-1",
		UserID:        "user-1",
		Title:         "senior-cv.pdf",
		ExtractedText: "Senior backend engineer with Go and Postgres experience.",
		ContentSHA256: "hash-1",
		CreatedAt:     now,
		ExpiresAt:     now.Add(7 * 24 * time.Hour),
		LatestRoast:   roastPayload,
		LatestImprove: improvePayload,
	}
	rWithoutHistory := domain.Resume{
		ID:            "res-2",
		UserID:        "user-1",
		Title:         "plain-cv.pdf",
		ExtractedText: "Product engineer building web apps with React and TypeScript.",
		ContentSHA256: "hash-2",
		CreatedAt:     now.Add(-time.Minute),
		ExpiresAt:     now.Add(7 * 24 * time.Hour),
	}

	_, err := store.CreateResume(ctx, rWithHistory)
	require.NoError(t, err)
	_, err = store.CreateResume(ctx, rWithoutHistory)
	require.NoError(t, err)

	got, err := svc.Get(ctx, rWithHistory.ID, "user-1")
	require.NoError(t, err)
	require.JSONEq(t, string(roastPayload), string(got.LatestRoast))
	require.JSONEq(t, string(improvePayload), string(got.LatestImprove))

	list, err := svc.List(ctx, "user-1")
	require.NoError(t, err)
	require.Len(t, list, 2)

	byID := make(map[string]domain.Resume, len(list))
	for _, item := range list {
		byID[item.ID] = item
	}

	require.JSONEq(t, string(roastPayload), string(byID[rWithHistory.ID].LatestRoast))
	require.JSONEq(t, string(improvePayload), string(byID[rWithHistory.ID].LatestImprove))
	require.Empty(t, byID[rWithoutHistory.ID].LatestRoast)
	require.Empty(t, byID[rWithoutHistory.ID].LatestImprove)
}

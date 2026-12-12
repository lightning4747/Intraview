package postgres_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/bow/intraview/apps/api/internal/domain"
	"github.com/bow/intraview/apps/api/internal/infrastructure/postgres/gen"
)

func TestStore_LatestCompletedRoastAndImprovePersistence(t *testing.T) {
	pool, _ := setupTestPostgres(t)
	store, _ := setupStoreAndRiver(t, pool, &stubLLMProvider{})
	ctx := context.Background()
	q := gen.New(pool)

	uid1, rid1 := seedUserAndResume(t, pool, 5)
	uid2, rid2 := seedUserAndResume(t, pool, 5)

	// Create a second resume for user 1 with no completed jobs.
	rid1Other := uuid.New()
	_, err := q.CreateResume(ctx, gen.CreateResumeParams{
		ID:            rid1Other,
		UserID:        uid1,
		Title:         "other-resume.pdf",
		ExtractedText: "Another resume belonging to user 1 without job history.",
		ContentSha256: "sha256-" + rid1Other.String(),
		ExpiresAt:     time.Now().UTC().Add(7 * 24 * time.Hour),
	})
	require.NoError(t, err)

	mildRoast := []byte(`{"spiceLevel":"mild","verdict":"Older mild roast","burnScore":3,"roasts":[{"section":"Summary","quote":"Hard worker","critique":"Generic"}],"closingNote":"Be specific."}`)
	extraRoast := []byte(`{"spiceLevel":"extra","verdict":"Latest extra roast","burnScore":9,"roasts":[{"section":"Experience","quote":"Built stuff","critique":"Zero numbers"}],"closingNote":"Measure impact."}`)
	improvePayload := []byte(`{"summary":"Tightened bullets","suggestions":[{"section":"Experience","reason":"Impact","before":"Built stuff","after":"Built payment service handling 2k RPS"}]}`)
	otherUserRoast := []byte(`{"spiceLevel":"medium","verdict":"Other user roast","burnScore":5,"roasts":[{"section":"Skills","quote":"Go","critique":"List projects"}],"closingNote":"Show usage."}`)

	now := time.Now().UTC()
	insertJob := func(id, userID, resumeID uuid.UUID, action, status string, payload []byte, createdAt time.Time, completedAt *time.Time) {
		t.Helper()
		_, execErr := pool.Exec(ctx,
			`INSERT INTO jobs (id, user_id, resume_id, action_type, status, model_used, result_payload, created_at, completed_at)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
			id, userID, resumeID, action, status, "stub-model", payload, createdAt, completedAt,
		)
		require.NoError(t, execErr)
	}

	tOlder := now.Add(-3 * time.Minute)
	tLatest := now.Add(-2 * time.Minute)
	tImprove := now.Add(-1 * time.Minute)

	// Earlier COMPLETED mild roast, then newer COMPLETED extra roast, then later FAILED & PENDING jobs.
	insertJob(uuid.New(), uid1, rid1, "roast", "COMPLETED", mildRoast, now.Add(-4*time.Minute), &tOlder)
	insertJob(uuid.New(), uid1, rid1, "roast", "COMPLETED", extraRoast, now.Add(-3*time.Minute), &tLatest)
	insertJob(uuid.New(), uid1, rid1, "roast", "FAILED", nil, now.Add(-30*time.Second), &now)
	insertJob(uuid.New(), uid1, rid1, "roast", "PENDING", nil, now, nil)

	// Completed improve job for user 1 resume 1.
	insertJob(uuid.New(), uid1, rid1, "improve", "COMPLETED", improvePayload, now.Add(-2*time.Minute), &tImprove)

	// Completed roast job for user 2 resume 2 (must never leak to user 1).
	insertJob(uuid.New(), uid2, rid2, "roast", "COMPLETED", otherUserRoast, now, &now)

	// 1. GetResumeByID returns the latest COMPLETED roast and improve payloads.
	got, err := store.GetResumeByID(ctx, rid1.String(), uid1.String())
	require.NoError(t, err)
	require.JSONEq(t, string(extraRoast), string(got.LatestRoast))
	require.JSONEq(t, string(improvePayload), string(got.LatestImprove))

	// 2. GetResumeByID for user 1's other resume has empty LatestRoast and LatestImprove.
	gotOther, err := store.GetResumeByID(ctx, rid1Other.String(), uid1.String())
	require.NoError(t, err)
	require.Empty(t, gotOther.LatestRoast)
	require.Empty(t, gotOther.LatestImprove)

	// 3. Cross-user GetResumeByID fails closed.
	_, err = store.GetResumeByID(ctx, rid2.String(), uid1.String())
	require.True(t, errors.Is(err, domain.ErrNotFound))

	// 4. ListResumesByUser attaches LatestRoast and LatestImprove only to matching resume.
	list, err := store.ListResumesByUser(ctx, uid1.String())
	require.NoError(t, err)
	require.Len(t, list, 2)

	byID := make(map[string]domain.Resume, len(list))
	for _, r := range list {
		byID[r.ID] = r
	}
	require.JSONEq(t, string(extraRoast), string(byID[rid1.String()].LatestRoast))
	require.JSONEq(t, string(improvePayload), string(byID[rid1.String()].LatestImprove))
	require.Empty(t, byID[rid1Other.String()].LatestRoast)
	require.Empty(t, byID[rid1Other.String()].LatestImprove)

	// 5. Edge cases: NULL completed_at loses to non-null completed_at (NULLS LAST),
	// and equal completed_at tie-breaks deterministically by created_at DESC.
	rid1Edge := uuid.New()
	_, err = q.CreateResume(ctx, gen.CreateResumeParams{
		ID:            rid1Edge,
		UserID:        uid1,
		Title:         "edge-resume.pdf",
		ExtractedText: "Edge case resume for ordering verification.",
		ContentSha256: "sha256-" + rid1Edge.String(),
		ExpiresAt:     time.Now().UTC().Add(7 * 24 * time.Hour),
	})
	require.NoError(t, err)

	nullCompletedRoast := []byte(`{"spiceLevel":"mild","verdict":"Null completed_at","burnScore":2,"roasts":[],"closingNote":""}`)
	tiedEarlierImprove := []byte(`{"summary":"Earlier created","suggestions":[]}`)
	tiedNewerImprove := []byte(`{"summary":"Newer created","suggestions":[]}`)

	tSame := now.Add(-1 * time.Minute)
	insertJob(uuid.New(), uid1, rid1Edge, "roast", "COMPLETED", nullCompletedRoast, now, nil)
	insertJob(uuid.New(), uid1, rid1Edge, "roast", "COMPLETED", extraRoast, now.Add(-5*time.Minute), &tOlder)
	insertJob(uuid.New(), uid1, rid1Edge, "improve", "COMPLETED", tiedEarlierImprove, now.Add(-3*time.Minute), &tSame)
	insertJob(uuid.New(), uid1, rid1Edge, "improve", "COMPLETED", tiedNewerImprove, now.Add(-2*time.Minute), &tSame)

	edgeGot, err := store.GetResumeByID(ctx, rid1Edge.String(), uid1.String())
	require.NoError(t, err)
	require.JSONEq(t, string(extraRoast), string(edgeGot.LatestRoast))
	require.JSONEq(t, string(tiedNewerImprove), string(edgeGot.LatestImprove))
}

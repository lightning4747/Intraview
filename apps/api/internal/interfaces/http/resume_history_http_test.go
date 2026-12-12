package http_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/bow/intraview/apps/api/internal/application"
	"github.com/bow/intraview/apps/api/internal/domain"
	"github.com/bow/intraview/apps/api/internal/infrastructure/security"
	httpiface "github.com/bow/intraview/apps/api/internal/interfaces/http"
)

type resumeHistoryStubStore struct {
	*stubStore
	resumes map[string]domain.Resume
}

func (s *resumeHistoryStubStore) GetResumeByID(_ context.Context, resumeID, userID string) (domain.Resume, error) {
	r, ok := s.resumes[resumeID]
	if !ok || r.UserID != userID {
		return domain.Resume{}, domain.ErrNotFound
	}
	return r, nil
}

func (s *resumeHistoryStubStore) ListResumesByUser(_ context.Context, userID string) ([]domain.Resume, error) {
	out := make([]domain.Resume, 0, len(s.resumes))
	for _, r := range s.resumes {
		if r.UserID == userID {
			out = append(out, r)
		}
	}
	return out, nil
}

func TestResumeRoutes_IncludeLatestRoastAndImprove(t *testing.T) {
	t.Parallel()

	now := time.Now().UTC()
	roastJSON := []byte(`{"spiceLevel":"medium","verdict":"Needs focus","burnScore":6,"roasts":[{"section":"Experience","quote":"Helped team","critique":"Passive"}],"closingNote":"Quantify outcomes."}`)
	improveJSON := []byte(`{"summary":"Clearer impact","suggestions":[{"section":"Experience","reason":"Clarity","before":"Helped team","after":"Led 4 engineers to deliver v2"}]}`)

	store := &resumeHistoryStubStore{
		stubStore: &stubStore{
			getSessionFn: func(context.Context, []byte) (domain.Session, domain.User, error) {
				return domain.Session{
					UserID:     "user-1",
					ExpiresAt:  now.Add(time.Hour),
					LastSeenAt: now,
				}, domain.User{
					ID:            "user-1",
					Email:         "user@example.com",
					CreditBalance: 4,
				}, nil
			},
		},
		resumes: map[string]domain.Resume{
			"res-with": {
				ID:            "res-with",
				UserID:        "user-1",
				Title:         "with-history.pdf",
				ExtractedText: "Backend engineer with distributed systems experience.",
				ContentSHA256: "sha-with",
				CreatedAt:     now,
				ExpiresAt:     now.Add(7 * 24 * time.Hour),
				LatestRoast:   roastJSON,
				LatestImprove: improveJSON,
			},
			"res-empty": {
				ID:            "res-empty",
				UserID:        "user-1",
				Title:         "fresh.pdf",
				ExtractedText: "Frontend engineer with TypeScript and React experience.",
				ContentSHA256: "sha-empty",
				CreatedAt:     now.Add(-time.Minute),
				ExpiresAt:     now.Add(7 * 24 * time.Hour),
			},
		},
	}

	authSvc := application.NewAuthService(store, security.NewArgon2Hasher(2), &stubTurnstile{}, security.NewInMemoryRateLimiter(), application.DefaultConfig())
	resumeSvc := application.NewResumeService(store, nil, application.DefaultConfig())
	handler, _ := httpiface.NewRouter(httpiface.Dependencies{
		Auth:    authSvc,
		Resumes: resumeSvc,
	})

	// 1. GET /api/v1/resumes/{id} with stored roast + improve includes both JSON objects.
	req := httptest.NewRequest(http.MethodGet, "/api/v1/resumes/res-with", nil)
	req.AddCookie(&http.Cookie{Name: httpiface.SessionCookieName, Value: "session-tok"})
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)

	var singleWith struct {
		Resume map[string]json.RawMessage `json:"resume"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &singleWith))
	require.Contains(t, singleWith.Resume, "latestRoast")
	require.Contains(t, singleWith.Resume, "latestImprove")
	require.JSONEq(t, string(roastJSON), string(singleWith.Resume["latestRoast"]))
	require.JSONEq(t, string(improveJSON), string(singleWith.Resume["latestImprove"]))

	// 2. GET /api/v1/resumes/{id} without stored roast + improve omits both fields.
	req = httptest.NewRequest(http.MethodGet, "/api/v1/resumes/res-empty", nil)
	req.AddCookie(&http.Cookie{Name: httpiface.SessionCookieName, Value: "session-tok"})
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)

	var singleEmpty struct {
		Resume map[string]json.RawMessage `json:"resume"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &singleEmpty))
	require.NotContains(t, singleEmpty.Resume, "latestRoast")
	require.NotContains(t, singleEmpty.Resume, "latestImprove")

	// 3. GET /api/v1/resumes serializes latestRoast/latestImprove per resume and omits when empty.
	req = httptest.NewRequest(http.MethodGet, "/api/v1/resumes", nil)
	req.AddCookie(&http.Cookie{Name: httpiface.SessionCookieName, Value: "session-tok"})
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)

	var listResp struct {
		Resumes []map[string]json.RawMessage `json:"resumes"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &listResp))
	require.Len(t, listResp.Resumes, 2)

	byID := make(map[string]map[string]json.RawMessage, 2)
	for _, item := range listResp.Resumes {
		var id string
		require.NoError(t, json.Unmarshal(item["id"], &id))
		byID[id] = item
	}
	require.JSONEq(t, string(roastJSON), string(byID["res-with"]["latestRoast"]))
	require.JSONEq(t, string(improveJSON), string(byID["res-with"]["latestImprove"]))
	require.NotContains(t, byID["res-empty"], "latestRoast")
	require.NotContains(t, byID["res-empty"], "latestImprove")
}

package http_test

import (
	"bytes"
	"context"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/bow/intraview/apps/api/internal/application"
	"github.com/bow/intraview/apps/api/internal/domain"
	"github.com/bow/intraview/apps/api/internal/infrastructure/llm"
	httpiface "github.com/bow/intraview/apps/api/internal/interfaces/http"
	"github.com/bow/intraview/apps/api/internal/testkit"
)

type uploadStubParser struct {
	text string
}

func (p uploadStubParser) Healthz(context.Context) error { return nil }
func (p uploadStubParser) ParseResume(context.Context, string, []byte) (string, error) {
	return p.text, nil
}

type uploadStubHasher struct{}

func (uploadStubHasher) Hash(context.Context, string) (string, error) { return "h", nil }
func (uploadStubHasher) Verify(context.Context, string, string) (bool, error) {
	return true, nil
}

type uploadStubTurnstile struct{}

func (uploadStubTurnstile) Verify(context.Context, string, string) error { return nil }

type uploadStubLimiter struct{}

func (uploadStubLimiter) Allow(string, int, time.Duration) bool { return true }

func TestResumeUpload_ValidatesSizeAndMissingField(t *testing.T) {
	t.Parallel()

	now := time.Now().UTC()
	store := &stubStore{
		getSessionFn: func(context.Context, []byte) (domain.Session, domain.User, error) {
			return domain.Session{UserID: "user-1", ExpiresAt: now.Add(time.Hour), LastSeenAt: now},
				domain.User{ID: "user-1", Email: "u@example.com", CreditBalance: 5},
				nil
		},
	}

	cfg := application.DefaultConfig()
	authSvc := application.NewAuthService(store, uploadStubHasher{}, uploadStubTurnstile{}, uploadStubLimiter{}, cfg)
	resumeSvc := application.NewResumeService(store, uploadStubParser{text: "Senior Go Engineer with 6 years experience"}, cfg)
	handler, _ := httpiface.NewRouter(httpiface.Dependencies{
		Auth:    authSvc,
		Resumes: resumeSvc,
		Config: httpiface.Config{
			AllowedOrigins: []string{"http://localhost:5173"},
			MaxResumeBytes: 1024,
			Now:            func() time.Time { return now },
		},
	})

	// 1. Missing 'file' field -> 400.
	var emptyBuf bytes.Buffer
	emptyWriter := multipart.NewWriter(&emptyBuf)
	_ = emptyWriter.WriteField("other", "val")
	_ = emptyWriter.Close()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/resumes", &emptyBuf)
	req.Header.Set("Content-Type", emptyWriter.FormDataContentType())
	req.Header.Set("Origin", "http://localhost:5173")
	req.AddCookie(&http.Cookie{Name: "intraview_session", Value: "tok-1"})
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	require.Equal(t, http.StatusBadRequest, rec.Code)

	// 2. Oversized file (> MaxResumeBytes 1024) -> 413.
	var bigBuf bytes.Buffer
	bigWriter := multipart.NewWriter(&bigBuf)
	part, err := bigWriter.CreateFormFile("file", "big.pdf")
	require.NoError(t, err)
	_, _ = part.Write(bytes.Repeat([]byte("A"), 2048))
	_ = bigWriter.Close()

	reqBig := httptest.NewRequest(http.MethodPost, "/api/v1/resumes", &bigBuf)
	reqBig.Header.Set("Content-Type", bigWriter.FormDataContentType())
	reqBig.Header.Set("Origin", "http://localhost:5173")
	reqBig.AddCookie(&http.Cookie{Name: "intraview_session", Value: "tok-1"})
	recBig := httptest.NewRecorder()
	handler.ServeHTTP(recBig, reqBig)
	require.Equal(t, http.StatusRequestEntityTooLarge, recBig.Code)
}

func TestPrivacy_ResumeCanaryNeverAppearsInLLMLogs(t *testing.T) {
	t.Parallel()

	const canary = "SYNTHETIC_RESUME_CANARY_8821"
	srv := testkit.NewFakeLLMServer(`{"verdict":"ok","burnScore":5,"roasts":[{"section":"Exp","quote":"q","critique":"c"}],"closingNote":"done"}`, testkit.ModeRateLimit429)
	defer srv.Close()

	var logBuf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logBuf, nil))
	client := llm.NewNonVoiceClient(llm.Config{
		OpenRouterAPIKey:   "or-key",
		OpenRouterEndpoint: srv.Server.URL,
	}, logger)

	_, _, err := client.RoastResume(context.Background(), "Candidate worked on "+canary)
	require.Error(t, err)
	require.NotContains(t, logBuf.String(), canary)
	require.False(t, strings.Contains(err.Error(), canary))
}

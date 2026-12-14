package docworker

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/bow/intraview/apps/api/internal/domain"
	"github.com/bow/intraview/apps/api/internal/infrastructure/security"
)

func TestParseResume_SignsRequestAndParsesText(t *testing.T) {
	secret := "super-secret"
	fixedNow := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		err = security.VerifyRequestWithNonce(
			secret,
			r.Header.Get(security.HeaderTimestamp),
			r.Header.Get(security.HeaderNonce),
			r.Header.Get(security.HeaderSignature),
			r.Method,
			r.URL.Path,
			body,
			fixedNow,
			nil,
		)
		require.NoError(t, err)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"text":"Extracted resume text"}`))
	}))
	defer srv.Close()

	c := NewClient(srv.URL, secret, nil)
	c.now = func() time.Time { return fixedNow }

	text, err := c.ParseResume(context.Background(), "resume.pdf", []byte("%PDF-1.4"))
	require.NoError(t, err)
	require.Equal(t, "Extracted resume text", text)
}

func TestParseResume_Maps422ToValidation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnprocessableEntity)
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "secret", nil)
	_, err := c.ParseResume(context.Background(), "bad.bin", []byte("garbage"))
	require.ErrorIs(t, err, domain.ErrValidation)
}

func TestJoinInterview_SignsRequest(t *testing.T) {
	secret := "super-secret"
	fixedNow := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/internal/interviews/iv-1/join", r.URL.Path)
		body, _ := io.ReadAll(r.Body)
		err := security.VerifyRequestWithNonce(
			secret,
			r.Header.Get(security.HeaderTimestamp),
			r.Header.Get(security.HeaderNonce),
			r.Header.Get(security.HeaderSignature),
			r.Method,
			r.URL.Path,
			body,
			fixedNow,
			nil,
		)
		require.NoError(t, err)
		w.WriteHeader(http.StatusAccepted)
	}))
	defer srv.Close()

	c := NewClient(srv.URL, secret, nil)
	c.now = func() time.Time { return fixedNow }

	err := c.JoinInterview(context.Background(), "iv-1", "room-1", domain.InterviewPlan{
		InterviewID: "iv-1",
		Identity:    "candidate-u1",
		MaxMinutes:  10,
	})
	require.NoError(t, err)
}

func TestHealthz_Unsigned(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/healthz", r.URL.Path)
		require.Empty(t, r.Header.Get(security.HeaderSignature))
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "secret", nil)
	require.NoError(t, c.Healthz(context.Background()))
}

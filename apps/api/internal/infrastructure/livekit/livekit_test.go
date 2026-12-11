package livekit

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestMintParticipantToken_ValidHS256AndClaims(t *testing.T) {
	fixedNow := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	c := NewClient(Config{
		Host:      "https://lk.example.com",
		APIKey:    "devkey",
		APISecret: "secret123",
		Now:       func() time.Time { return fixedNow },
	})
	require.Equal(t, "wss://lk.example.com", c.WSURL())

	tok, err := c.MintParticipantToken(context.Background(), "room-1", "candidate-u1", "Candidate", 20*time.Minute)
	require.NoError(t, err)

	var claims jwtClaims
	err = verifyHS256JWT("secret123", tok, &claims)
	require.NoError(t, err)
	require.Equal(t, "devkey", claims.Iss)
	require.Equal(t, "candidate-u1", claims.Sub)
	require.Equal(t, "room-1", claims.Video.Room)
	require.True(t, claims.Video.RoomJoin)
	require.Equal(t, fixedNow.Add(20*time.Minute).Unix(), claims.Exp)
}

func TestVerifyWebhook(t *testing.T) {
	fixedNow := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	c := NewClient(Config{
		Host:      "wss://lk.example.com",
		APIKey:    "devkey",
		APISecret: "secret123",
		Now:       func() time.Time { return fixedNow },
	})

	body := []byte(`{"event":"room_finished","room":{"name":"intraview-abc"}}`)
	sum := sha256.Sum256(body)
	tok, err := signHS256JWT("secret123", webhookClaims{
		Iss:    "devkey",
		Exp:    fixedNow.Add(time.Minute).Unix(),
		SHA256: base64.StdEncoding.EncodeToString(sum[:]),
	})
	require.NoError(t, err)

	req := httptest.NewRequest(http.MethodPost, "/webhooks/livekit", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+tok)

	evt, err := c.VerifyWebhook(req)
	require.NoError(t, err)
	require.Equal(t, "room_finished", evt.Event)
	require.Equal(t, "intraview-abc", evt.RoomName)

	// Tampered body must fail
	tampered := httptest.NewRequest(http.MethodPost, "/webhooks/livekit", bytes.NewReader([]byte(`{"event":"room_finished","room":{"name":"other"}}`)))
	tampered.Header.Set("Authorization", tok)
	_, err = c.VerifyWebhook(tampered)
	require.Error(t, err)

	// Wrong secret must fail
	badTok, _ := signHS256JWT("wrong-secret", webhookClaims{
		Iss:    "devkey",
		Exp:    fixedNow.Add(time.Minute).Unix(),
		SHA256: base64.StdEncoding.EncodeToString(sum[:]),
	})
	badReq := httptest.NewRequest(http.MethodPost, "/webhooks/livekit", bytes.NewReader(body))
	badReq.Header.Set("Authorization", badTok)
	_, err = c.VerifyWebhook(badReq)
	require.Error(t, err)
}

func TestCreateRoom_SendsTwirpRequest(t *testing.T) {
	var gotPath string
	var gotAuth string
	var gotBody map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	c := NewClient(Config{
		Host:      srv.URL,
		APIKey:    "devkey",
		APISecret: "secret123",
	})

	err := c.CreateRoom(context.Background(), "intraview-123", 2, 30)
	require.NoError(t, err)
	require.Equal(t, "/twirp/livekit.RoomService/CreateRoom", gotPath)
	require.Contains(t, gotAuth, "Bearer ")
	require.Equal(t, "intraview-123", gotBody["name"])
	require.Equal(t, float64(2), gotBody["max_participants"])
	require.Equal(t, float64(30), gotBody["empty_timeout"])
}

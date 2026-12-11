package livekit

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	interfaceshttp "github.com/bow/intraview/apps/api/internal/interfaces/http"
)

const (
	defaultAgentName = "intraview-agent"
	maxWebhookBytes  = 1 << 20 // 1 MiB
)

// Config configures the LiveKit Cloud client and webhook verifier.
type Config struct {
	Host       string
	APIKey     string
	APISecret  string
	AgentName  string
	HTTPClient *http.Client
	Now        func() time.Time
}

// Client implements domain.LiveKitClient and http.LiveKitWebhookVerifier.
type Client struct {
	wsURL      string
	httpURL    string
	apiKey     string
	apiSecret  string
	agentName  string
	httpClient *http.Client
	now        func() time.Time
}

// NewClient constructs a LiveKit client.
func NewClient(cfg Config) *Client {
	wsURL, httpURL := normalizeHostURLs(cfg.Host)
	agentName := cfg.AgentName
	if agentName == "" {
		agentName = defaultAgentName
	}
	httpClient := cfg.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 10 * time.Second}
	}
	nowFn := cfg.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	return &Client{
		wsURL:      wsURL,
		httpURL:    httpURL,
		apiKey:     cfg.APIKey,
		apiSecret:  cfg.APISecret,
		agentName:  agentName,
		httpClient: httpClient,
		now:        nowFn,
	}
}

func normalizeHostURLs(host string) (wsURL, httpURL string) {
	trimmed := strings.TrimRight(strings.TrimSpace(host), "/")
	switch {
	case strings.HasPrefix(trimmed, "wss://"):
		return trimmed, "https://" + strings.TrimPrefix(trimmed, "wss://")
	case strings.HasPrefix(trimmed, "ws://"):
		return trimmed, "http://" + strings.TrimPrefix(trimmed, "ws://")
	case strings.HasPrefix(trimmed, "https://"):
		return "wss://" + strings.TrimPrefix(trimmed, "https://"), trimmed
	case strings.HasPrefix(trimmed, "http://"):
		return "ws://" + strings.TrimPrefix(trimmed, "http://"), trimmed
	case trimmed == "":
		return "", ""
	default:
		return "wss://" + trimmed, "https://" + trimmed
	}
}

func (c *Client) WSURL() string {
	return c.wsURL
}

type videoGrant struct {
	RoomCreate     bool   `json:"roomCreate,omitempty"`
	RoomAdmin      bool   `json:"roomAdmin,omitempty"`
	RoomJoin       bool   `json:"roomJoin,omitempty"`
	Room           string `json:"room,omitempty"`
	CanPublish     bool   `json:"canPublish,omitempty"`
	CanSubscribe   bool   `json:"canSubscribe,omitempty"`
	CanPublishData bool   `json:"canPublishData,omitempty"`
}

type jwtClaims struct {
	Iss   string     `json:"iss"`
	Sub   string     `json:"sub,omitempty"`
	Name  string     `json:"name,omitempty"`
	Nbf   int64      `json:"nbf,omitempty"`
	Exp   int64      `json:"exp,omitempty"`
	Video videoGrant `json:"video"`
}

func (c *Client) MintParticipantToken(_ context.Context, roomName, identity, name string, ttl time.Duration) (string, error) {
	if c.apiKey == "" || c.apiSecret == "" {
		return "", errors.New("livekit api key/secret not configured")
	}
	now := c.now().UTC()
	claims := jwtClaims{
		Iss:  c.apiKey,
		Sub:  identity,
		Name: name,
		Nbf:  now.Add(-5 * time.Second).Unix(),
		Exp:  now.Add(ttl).Unix(),
		Video: videoGrant{
			RoomJoin:       true,
			Room:           roomName,
			CanPublish:     true,
			CanSubscribe:   true,
			CanPublishData: true,
		},
	}
	return signHS256JWT(c.apiSecret, claims)
}

func (c *Client) mintAdminToken(roomName string) (string, error) {
	if c.apiKey == "" || c.apiSecret == "" {
		return "", errors.New("livekit api key/secret not configured")
	}
	now := c.now().UTC()
	claims := jwtClaims{
		Iss: c.apiKey,
		Nbf: now.Add(-5 * time.Second).Unix(),
		Exp: now.Add(60 * time.Second).Unix(),
		Video: videoGrant{
			RoomCreate: true,
			RoomAdmin:  true,
			Room:       roomName,
		},
	}
	return signHS256JWT(c.apiSecret, claims)
}

func (c *Client) CreateRoom(ctx context.Context, roomName string, maxParticipants, emptyTimeoutSeconds int) error {
	if c.httpURL == "" {
		return errors.New("livekit host not configured")
	}
	payload := map[string]any{
		"name":             roomName,
		"max_participants": maxParticipants,
		"empty_timeout":    emptyTimeoutSeconds,
	}
	return c.postTwirp(ctx, "/twirp/livekit.RoomService/CreateRoom", roomName, payload)
}

func (c *Client) DispatchAgent(ctx context.Context, roomName string, metadata []byte) error {
	if c.httpURL == "" {
		return errors.New("livekit host not configured")
	}
	payload := map[string]any{
		"room":       roomName,
		"agent_name": c.agentName,
		"metadata":   string(metadata),
	}
	return c.postTwirp(ctx, "/twirp/livekit.AgentDispatchService/CreateDispatch", roomName, payload)
}

func (c *Client) postTwirp(ctx context.Context, path, roomName string, payload any) error {
	tok, err := c.mintAdminToken(roomName)
	if err != nil {
		return err
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.httpURL+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+tok)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return fmt.Errorf("livekit twirp %s status %d: %s", path, resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	return nil
}

type webhookClaims struct {
	Iss    string `json:"iss"`
	Exp    int64  `json:"exp,omitempty"`
	SHA256 string `json:"sha256"`
}

type webhookPayload struct {
	Event string `json:"event"`
	Room  struct {
		Name string `json:"name"`
	} `json:"room"`
}

// VerifyWebhook verifies LiveKit's Authorization JWT and SHA-256 body digest.
func (c *Client) VerifyWebhook(r *http.Request) (interfaceshttp.LiveKitWebhookEvent, error) {
	if c.apiKey == "" || c.apiSecret == "" {
		return interfaceshttp.LiveKitWebhookEvent{}, errors.New("livekit webhook credentials not configured")
	}
	authHeader := strings.TrimSpace(r.Header.Get("Authorization"))
	if authHeader == "" {
		return interfaceshttp.LiveKitWebhookEvent{}, errors.New("missing authorization header")
	}
	tokenStr := strings.TrimSpace(strings.TrimPrefix(authHeader, "Bearer "))

	body, err := io.ReadAll(io.LimitReader(r.Body, maxWebhookBytes))
	if err != nil {
		return interfaceshttp.LiveKitWebhookEvent{}, err
	}

	var claims webhookClaims
	if err := verifyHS256JWT(c.apiSecret, tokenStr, &claims); err != nil {
		return interfaceshttp.LiveKitWebhookEvent{}, err
	}
	if claims.Iss != c.apiKey {
		return interfaceshttp.LiveKitWebhookEvent{}, errors.New("invalid webhook issuer")
	}
	if claims.Exp > 0 && c.now().UTC().Unix() > claims.Exp+30 {
		return interfaceshttp.LiveKitWebhookEvent{}, errors.New("expired webhook token")
	}

	sum := sha256.Sum256(body)
	expectedDigest := base64.StdEncoding.EncodeToString(sum[:])
	if !hmac.Equal([]byte(claims.SHA256), []byte(expectedDigest)) {
		return interfaceshttp.LiveKitWebhookEvent{}, errors.New("webhook body sha256 mismatch")
	}

	var payload webhookPayload
	if err := json.Unmarshal(body, &payload); err != nil {
		return interfaceshttp.LiveKitWebhookEvent{}, fmt.Errorf("decode webhook payload: %w", err)
	}
	return interfaceshttp.LiveKitWebhookEvent{
		Event:    payload.Event,
		RoomName: payload.Room.Name,
	}, nil
}

func signHS256JWT(secret string, claims any) (string, error) {
	headerBytes, _ := json.Marshal(map[string]string{
		"alg": "HS256",
		"typ": "JWT",
	})
	claimsBytes, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	hEnc := base64.RawURLEncoding.EncodeToString(headerBytes)
	cEnc := base64.RawURLEncoding.EncodeToString(claimsBytes)
	signingInput := hEnc + "." + cEnc

	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(signingInput))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return signingInput + "." + sig, nil
}

func verifyHS256JWT(secret, token string, outClaims any) error {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return errors.New("malformed jwt")
	}
	headerBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return errors.New("invalid jwt header")
	}
	var hdr struct {
		Alg string `json:"alg"`
	}
	if err := json.Unmarshal(headerBytes, &hdr); err != nil || hdr.Alg != "HS256" {
		return errors.New("unsupported jwt alg")
	}

	providedSig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return errors.New("invalid jwt signature encoding")
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(parts[0] + "." + parts[1]))
	expectedSig := mac.Sum(nil)
	if !hmac.Equal(providedSig, expectedSig) {
		return errors.New("invalid jwt signature")
	}

	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return errors.New("invalid jwt payload")
	}
	return json.Unmarshal(payloadBytes, outClaims)
}

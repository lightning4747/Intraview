package docworker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"

	"github.com/bow/intraview/apps/api/internal/domain"
	"github.com/bow/intraview/apps/api/internal/infrastructure/security"
)

const (
	parseTimeout    = 30 * time.Second
	maxWorkerResp   = 2 << 20 // 2 MiB
	defaultHTTPWait = 35 * time.Second
)

// Client communicates with the Python doc/voice worker over HTTP with HMAC auth.
type Client struct {
	baseURL    string
	hmacSecret string
	httpClient *http.Client
	now        func() time.Time
}

// NewClient constructs a worker client.
func NewClient(baseURL, hmacSecret string, httpClient *http.Client) *Client {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: defaultHTTPWait}
	}
	return &Client{
		baseURL:    strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		hmacSecret: hmacSecret,
		httpClient: httpClient,
		now:        time.Now,
	}
}

// Healthz calls unsigned GET /healthz on the worker.
func (c *Client) Healthz(ctx context.Context) error {
	if c.baseURL == "" {
		return errors.New("worker base url not configured")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/healthz", nil)
	if err != nil {
		return err
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("worker healthz returned status %d", resp.StatusCode)
	}
	return nil
}

// ParseResume sends raw document bytes to HMAC-signed POST /internal/parse with a 10s timeout.
func (c *Client) ParseResume(ctx context.Context, _ string, data []byte) (string, error) {
	if c.baseURL == "" {
		return "", errors.New("worker base url not configured")
	}
	parseCtx, cancel := context.WithTimeout(ctx, parseTimeout)
	defer cancel()

	path := "/internal/parse"
	req, err := c.newSignedRequest(parseCtx, http.MethodPost, path, "application/octet-stream", data)
	if err != nil {
		return "", err
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("worker parse request: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxWorkerResp))
	if err != nil {
		return "", err
	}
	if resp.StatusCode == http.StatusRequestEntityTooLarge || resp.StatusCode == http.StatusUnprocessableEntity {
		return "", fmt.Errorf("%w: invalid resume document", domain.ErrValidation)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("worker parse returned status %d", resp.StatusCode)
	}

	var out struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return "", fmt.Errorf("decode worker parse response: %w", err)
	}
	return out.Text, nil
}

// JoinInterview calls HMAC-signed POST /internal/interviews/{id}/join on the worker.
func (c *Client) JoinInterview(ctx context.Context, interviewID, roomName string, plan domain.InterviewPlan) error {
	if c.baseURL == "" {
		return errors.New("worker base url not configured")
	}
	payload, err := json.Marshal(struct {
		RoomName string               `json:"roomName"`
		Plan     domain.InterviewPlan `json:"plan"`
	}{
		RoomName: roomName,
		Plan:     plan,
	})
	if err != nil {
		return err
	}

	path := "/internal/interviews/" + interviewID + "/join"
	req, err := c.newSignedRequest(ctx, http.MethodPost, path, "application/json", payload)
	if err != nil {
		return err
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("worker join returned status %d", resp.StatusCode)
	}
	return nil
}

func (c *Client) newSignedRequest(ctx context.Context, method, path, contentType string, body []byte) (*http.Request, error) {
	ts := c.now().UTC().Unix()
	nonce := uuid.NewString()
	sig, err := security.SignRequestWithNonce(c.hmacSecret, ts, nonce, method, path, body)
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	req.Header.Set(security.HeaderTimestamp, strconv.FormatInt(ts, 10))
	req.Header.Set(security.HeaderNonce, nonce)
	req.Header.Set(security.HeaderSignature, sig)
	otel.GetTextMapPropagator().Inject(ctx, propagation.HeaderCarrier(req.Header))
	return req, nil
}

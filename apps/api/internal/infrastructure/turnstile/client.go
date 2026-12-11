package turnstile

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/bow/intraview/apps/api/internal/domain"
)

const DefaultEndpoint = "https://challenges.cloudflare.com/turnstile/v0/siteverify"

// Client verifies Cloudflare Turnstile tokens server-side.
// It fails closed unless testMode is explicitly enabled for local development.
type Client struct {
	secret     string
	testMode   bool
	endpoint   string
	httpClient *http.Client
}

// NewClient constructs a TurnstileVerifier.
func NewClient(secret string, testMode bool, endpoint string, httpClient *http.Client) *Client {
	if endpoint == "" {
		endpoint = DefaultEndpoint
	}
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 5 * time.Second}
	}
	return &Client{
		secret:     secret,
		testMode:   testMode,
		endpoint:   endpoint,
		httpClient: httpClient,
	}
}

func (c *Client) Verify(ctx context.Context, token, remoteIP string) error {
	if c.testMode {
		return nil
	}
	if c.secret == "" || strings.TrimSpace(token) == "" {
		return domain.ErrTurnstileFailed
	}

	form := url.Values{}
	form.Set("secret", c.secret)
	form.Set("response", token)
	if remoteIP != "" {
		form.Set("remoteip", remoteIP)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return domain.ErrTurnstileFailed
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return domain.ErrTurnstileFailed
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return domain.ErrTurnstileFailed
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return domain.ErrTurnstileFailed
	}

	var parsed struct {
		Success bool `json:"success"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil || !parsed.Success {
		return domain.ErrTurnstileFailed
	}
	return nil
}

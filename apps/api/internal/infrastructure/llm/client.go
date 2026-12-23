package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/bow/intraview/apps/api/internal/domain"
)

const (
	DefaultOpenRouterEndpoint = "https://openrouter.ai/api/v1/chat/completions"
	DefaultOpenRouterModel    = "meta-llama/llama-3.3-70b-instruct:free"
	DefaultGroqEndpoint       = "https://api.groq.com/openai/v1/chat/completions"
	DefaultGroqModel          = "openai/gpt-oss-120b"
	maxResponseBytes          = 1 << 20 // 1 MiB
)

// ProviderConfig configures an OpenAI-compatible chat completions provider.
type ProviderConfig struct {
	Name     string
	Endpoint string
	APIKey   string
	Model    string
}

// Config configures the primary + fallback LLM provider chain.
type Config struct {
	OpenRouterAPIKey   string
	OpenRouterModel    string
	OpenRouterEndpoint string
	GroqAPIKey         string
	GroqModel          string
	GroqEndpoint       string
	HTTPClient         *http.Client
}

// Client implements domain.LLMProvider using OpenRouter (:free) primary and Groq fallback.
type Client struct {
	providers  []ProviderConfig
	httpClient *http.Client
	logger     *slog.Logger
}

// NewClient constructs an LLMProvider chain. Providers without an API key are skipped.
func NewClient(cfg Config, logger *slog.Logger) *Client {
	return newClient(cfg, true, logger)
}

// NewNonVoiceClient constructs an LLMProvider chain for non-voice workloads (OpenRouter only).
// Groq configuration is explicitly ignored so non-voice operations never invoke Groq.
func NewNonVoiceClient(cfg Config, logger *slog.Logger) *Client {
	return newClient(cfg, false, logger)
}

// PrimaryModel returns the configured primary provider model identifier.
func (c *Client) PrimaryModel() string {
	if len(c.providers) == 0 {
		return ""
	}
	return c.providers[0].Model
}

func newClient(cfg Config, includeGroq bool, logger *slog.Logger) *Client {
	if logger == nil {
		logger = slog.Default()
	}
	httpClient := cfg.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 90 * time.Second}
	}

	var providers []ProviderConfig
	if orKey := strings.TrimSpace(cfg.OpenRouterAPIKey); orKey != "" {
		ep := strings.TrimSpace(cfg.OpenRouterEndpoint)
		if ep == "" {
			ep = DefaultOpenRouterEndpoint
		}
		model := strings.TrimSpace(cfg.OpenRouterModel)
		if model == "" {
			model = DefaultOpenRouterModel
		}
		providers = append(providers, ProviderConfig{
			Name:     "openrouter",
			Endpoint: ep,
			APIKey:   orKey,
			Model:    model,
		})
	}
	if includeGroq {
		if groqKey := strings.TrimSpace(cfg.GroqAPIKey); groqKey != "" {
			ep := strings.TrimSpace(cfg.GroqEndpoint)
			if ep == "" {
				ep = DefaultGroqEndpoint
			}
			model := strings.TrimSpace(cfg.GroqModel)
			if model == "" {
				model = DefaultGroqModel
			}
			providers = append(providers, ProviderConfig{
				Name:     "groq",
				Endpoint: ep,
				APIKey:   groqKey,
				Model:    model,
			})
		}
	}

	return &Client{
		providers:  providers,
		httpClient: httpClient,
		logger:     logger,
	}
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type reasoningOptions struct {
	Enabled bool `json:"enabled"`
}

type chatRequest struct {
	Model          string            `json:"model"`
	Messages       []chatMessage     `json:"messages"`
	Temperature    float64           `json:"temperature"`
	ResponseFormat *responseFormat   `json:"response_format,omitempty"`
	Reasoning      *reasoningOptions `json:"reasoning,omitempty"`
}

type responseFormat struct {
	Type string `json:"type"`
}

type chatResponse struct {
	Choices []struct {
		Message chatMessage `json:"message"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

func (c *Client) RoastResume(ctx context.Context, resumeText string) (domain.RoastResult, string, error) {
	msgs := buildRoastMessages(resumeText)
	res, model, err := runStructured(ctx, c, "roast", false, msgs, func(raw string) (domain.RoastResult, error) {
		var r domain.RoastResult
		if err := json.Unmarshal([]byte(stripCodeFences(raw)), &r); err != nil {
			return domain.RoastResult{}, fmt.Errorf("%w: invalid json: %v", domain.ErrValidation, err)
		}
		if err := domain.ValidateRoastResult(&r); err != nil {
			return domain.RoastResult{}, err
		}
		return r, nil
	})
	return res, model, err
}

func (c *Client) ImproveResume(ctx context.Context, resumeText string) (domain.ImproveResult, string, error) {
	msgs := buildImproveMessages(resumeText)
	return runStructured(ctx, c, "improve", false, msgs, func(raw string) (domain.ImproveResult, error) {
		var r domain.ImproveResult
		if err := json.Unmarshal([]byte(stripCodeFences(raw)), &r); err != nil {
			return domain.ImproveResult{}, fmt.Errorf("%w: invalid json: %v", domain.ErrValidation, err)
		}
		if err := domain.ValidateImproveResult(&r); err != nil {
			return domain.ImproveResult{}, err
		}
		for _, s := range r.Suggestions {
			if strings.Count(resumeText, s.Before) != 1 {
				return domain.ImproveResult{}, fmt.Errorf("%w: suggestion 'before' must appear exactly once in resume", domain.ErrValidation)
			}
		}
		return r, nil
	})
}

func (c *Client) GenerateInterviewQuestions(ctx context.Context, resumeText, style string, count int) ([]domain.LiveKitQuestion, error) {
	if count <= 0 {
		count = 5
	}
	msgs := buildInterviewQuestionsMessages(resumeText, style, count)
	res, _, err := runStructured(ctx, c, "interview_questions", true, msgs, func(raw string) ([]domain.LiveKitQuestion, error) {
		var wrapper struct {
			Questions []domain.LiveKitQuestion `json:"questions"`
		}
		if err := json.Unmarshal([]byte(stripCodeFences(raw)), &wrapper); err != nil {
			return nil, fmt.Errorf("%w: invalid json: %v", domain.ErrValidation, err)
		}
		if len(wrapper.Questions) == 0 {
			return nil, fmt.Errorf("%w: questions array must not be empty", domain.ErrValidation)
		}
		for i := range wrapper.Questions {
			wrapper.Questions[i].Index = i
			if strings.TrimSpace(wrapper.Questions[i].Text) == "" {
				return nil, fmt.Errorf("%w: question %d text is empty", domain.ErrValidation, i)
			}
			if strings.TrimSpace(wrapper.Questions[i].Topic) == "" {
				wrapper.Questions[i].Topic = "General"
			}
		}
		return wrapper.Questions, nil
	})
	return res, err
}

func (c *Client) ScoreInterview(ctx context.Context, resumeText string, turns []domain.TranscriptTurn) (domain.InterviewEvaluation, error) {
	msgs := buildScoreInterviewMessages(resumeText, turns)
	res, _, err := runStructured(ctx, c, "score_interview", true, msgs, func(raw string) (domain.InterviewEvaluation, error) {
		var e domain.InterviewEvaluation
		if err := json.Unmarshal([]byte(stripCodeFences(raw)), &e); err != nil {
			return domain.InterviewEvaluation{}, fmt.Errorf("%w: invalid json: %v", domain.ErrValidation, err)
		}
		if err := domain.ValidateInterviewEvaluation(&e); err != nil {
			return domain.InterviewEvaluation{}, err
		}
		return e, nil
	})
	return res, err
}

func runStructured[T any](
	ctx context.Context,
	c *Client,
	action string,
	allowGroq bool,
	baseMessages []chatMessage,
	parseAndValidate func(raw string) (T, error),
) (T, string, error) {
	var zero T
	var eligible []ProviderConfig
	for _, p := range c.providers {
		if !allowGroq && p.Name == "groq" {
			continue
		}
		eligible = append(eligible, p)
	}
	if len(eligible) == 0 {
		if !allowGroq {
			return zero, "", errors.New("no non-voice llm providers configured")
		}
		return zero, "", errors.New("no llm providers configured")
	}

	var lastErr error
	for _, p := range eligible {
		msgs := make([]chatMessage, len(baseMessages))
		copy(msgs, baseMessages)

		for attempt := 0; attempt < 2; attempt++ {
			raw, callErr := c.callChat(ctx, p, msgs)
			if callErr != nil {
				lastErr = callErr
				c.logger.WarnContext(ctx, "llm provider request failed",
					"provider", p.Name,
					"model", p.Model,
					"action", action,
					"attempt", attempt+1,
					"error", callErr.Error(),
				)
				break // transport/HTTP error: move to fallback provider
			}

			parsed, valErr := parseAndValidate(raw)
			if valErr == nil {
				return parsed, p.Model, nil
			}
			lastErr = valErr
			c.logger.WarnContext(ctx, "llm schema validation failed",
				"provider", p.Name,
				"model", p.Model,
				"action", action,
				"attempt", attempt+1,
				"error", valErr.Error(),
			)
			if attempt == 0 {
				msgs = append(msgs,
					chatMessage{Role: "assistant", Content: raw},
					chatMessage{Role: "user", Content: fmt.Sprintf("Your previous JSON failed validation (%v). Return ONLY valid JSON matching the schema.", valErr)},
				)
			}
		}
	}

	if lastErr == nil {
		if !allowGroq {
			return zero, "", errors.New("no non-voice llm providers configured")
		}
		return zero, "", errors.New("no llm providers configured")
	}
	return zero, "", fmt.Errorf("all llm providers failed: %w", lastErr)
}

func (c *Client) callChat(ctx context.Context, p ProviderConfig, messages []chatMessage) (string, error) {
	reqPayload := chatRequest{
		Model:          p.Model,
		Messages:       messages,
		Temperature:    0.3,
		ResponseFormat: &responseFormat{Type: "json_object"},
	}
	if p.Name == "openrouter" {
		reqPayload.Reasoning = &reasoningOptions{Enabled: false}
	}
	body, err := json.Marshal(reqPayload)
	if err != nil {
		return "", err
	}

	attemptCtx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(attemptCtx, http.MethodPost, p.Endpoint, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+p.APIKey)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return "", err
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("provider %s returned status %d", p.Name, resp.StatusCode)
	}

	var parsed chatResponse
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return "", fmt.Errorf("decode provider %s response: %w", p.Name, err)
	}
	if parsed.Error != nil && parsed.Error.Message != "" {
		return "", fmt.Errorf("provider %s error: %s", p.Name, parsed.Error.Message)
	}
	if len(parsed.Choices) == 0 || strings.TrimSpace(parsed.Choices[0].Message.Content) == "" {
		return "", fmt.Errorf("provider %s returned empty choices", p.Name)
	}
	return parsed.Choices[0].Message.Content, nil
}

func stripCodeFences(raw string) string {
	s := strings.TrimSpace(raw)
	if strings.HasPrefix(s, "```") {
		if idx := strings.IndexByte(s, '\n'); idx != -1 {
			s = s[idx+1:]
		}
		if end := strings.LastIndex(s, "```"); end != -1 {
			s = s[:end]
		}
	}
	return strings.TrimSpace(s)
}

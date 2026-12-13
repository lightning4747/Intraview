package testkit

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"time"
)

// ProviderMode scripts deterministic failure and success behaviors for fake LLM/HTTP providers.
type ProviderMode string

const (
	ModeOK            ProviderMode = "ok"
	ModeInvalidSchema ProviderMode = "invalid_schema"
	ModeMalformedJSON ProviderMode = "malformed_json"
	ModeRateLimit429  ProviderMode = "rate_limit_429"
	ModeAuth401       ProviderMode = "auth_401"
	ModeUnavail503    ProviderMode = "unavailable_503"
	ModePartialBody   ProviderMode = "partial_body"
	ModeTimeout       ProviderMode = "timeout"
)

// FakeLLMServer is a deterministic httptest.Server simulating OpenRouter / Groq chat completions.
type FakeLLMServer struct {
	Server *httptest.Server

	mu       sync.Mutex
	sequence []ProviderMode
	payload  string
	calls    int
	bodies   []string
	delay    time.Duration
}

// NewFakeLLMServer constructs a fake OpenAI-compatible chat completions server.
// Pass a sequence of modes (one per call; once exhausted, repeats the last mode).
func NewFakeLLMServer(payload string, sequence ...ProviderMode) *FakeLLMServer {
	if len(sequence) == 0 {
		sequence = []ProviderMode{ModeOK}
	}
	f := &FakeLLMServer{
		sequence: sequence,
		payload:  payload,
		delay:    200 * time.Millisecond,
	}
	f.Server = httptest.NewServer(http.HandlerFunc(f.handle))
	return f
}

func (f *FakeLLMServer) SetTimeoutDelay(d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.delay = d
}

func (f *FakeLLMServer) Calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

func (f *FakeLLMServer) Bodies() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]string, len(f.bodies))
	copy(out, f.bodies)
	return out
}

func (f *FakeLLMServer) Close() {
	f.Server.Close()
}

func (f *FakeLLMServer) handle(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)

	f.mu.Lock()
	idx := f.calls
	if idx >= len(f.sequence) {
		idx = len(f.sequence) - 1
	}
	mode := f.sequence[idx]
	f.calls++
	f.bodies = append(f.bodies, string(raw))
	delay := f.delay
	payload := f.payload
	f.mu.Unlock()

	switch mode {
	case ModeTimeout:
		select {
		case <-time.After(delay):
		case <-r.Context().Done():
			return
		}
		w.WriteHeader(http.StatusGatewayTimeout)
	case ModeAuth401:
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"invalid api key"}}`))
	case ModeRateLimit429:
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"message":"rate limit exceeded"}}`))
	case ModeUnavail503:
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"error":{"message":"upstream unavailable"}}`))
	case ModePartialBody:
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"truncated":`))
	case ModeMalformedJSON:
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]any{"role": "assistant", "content": "not json"}}},
		})
	case ModeInvalidSchema:
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]any{"role": "assistant", "content": "{}"}}},
		})
	default:
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]any{"role": "assistant", "content": payload}}},
		})
	}
}

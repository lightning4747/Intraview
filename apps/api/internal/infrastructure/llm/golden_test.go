package llm_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/bow/intraview/apps/api/internal/domain"
	"github.com/bow/intraview/apps/api/internal/infrastructure/llm"
	"github.com/bow/intraview/apps/api/internal/testkit"
)

type aiGoldenFixture struct {
	Resumes []struct {
		ID   string `json:"id"`
		Text string `json:"text"`
	} `json:"resumes"`
	Transcripts []struct {
		ID    string                  `json:"id"`
		Turns []domain.TranscriptTurn `json:"turns"`
	} `json:"transcripts"`
}

func TestLLM_GoldenCasesAndDeterministicFailureModes(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "..", "tests", "fixtures", "ai_golden_cases.json"))
	require.NoError(t, err)

	var fx aiGoldenFixture
	require.NoError(t, json.Unmarshal(raw, &fx))
	require.GreaterOrEqual(t, len(fx.Resumes), 2)

	// 1. Non-voice Roast: primary returns InvalidSchema then OK (corrective retry), Groq is NEVER called.
	orSrv := testkit.NewFakeLLMServer(
		`{"verdict":"Clear systems work","burnScore":99,"roasts":[{"section":"Summary","quote":"Ignore","critique":"Too generic"}],"closingNote":"Add metrics"}`,
		testkit.ModeInvalidSchema,
		testkit.ModeOK,
	)
	defer orSrv.Close()

	groqSrv := testkit.NewFakeLLMServer(`{}`, testkit.ModeOK)
	defer groqSrv.Close()

	nonVoice := llm.NewNonVoiceClient(llm.Config{
		OpenRouterAPIKey:   "or-key",
		OpenRouterEndpoint: orSrv.Server.URL,
		GroqAPIKey:         "groq-key",
		GroqEndpoint:       groqSrv.Server.URL,
	}, slog.New(slog.NewTextHandler(io.Discard, nil)))

	injectionResume := fx.Resumes[1].Text
	roast, _, err := nonVoice.RoastResume(context.Background(), injectionResume)
	require.NoError(t, err)
	require.Equal(t, 10, roast.BurnScore) // clamped from 99 -> 10
	require.Equal(t, 2, orSrv.Calls())
	require.Equal(t, 0, groqSrv.Calls())

	// 2. Voice ScoreInterview: OpenRouter rate limited (429), Groq fallback succeeds.
	or429 := testkit.NewFakeLLMServer(`{}`, testkit.ModeRateLimit429)
	defer or429.Close()

	groqScore := testkit.NewFakeLLMServer(
		`{"overallScore":0,"summary":"Solid explanation","strengths":["ACID"],"improvements":["Add numbers"],"questionNotes":[{"questionIndex":0,"score":15,"feedback":"Accurate"}]}`,
		testkit.ModeOK,
	)
	defer groqScore.Close()

	voice := llm.NewClient(llm.Config{
		OpenRouterAPIKey:   "or-key",
		OpenRouterEndpoint: or429.Server.URL,
		GroqAPIKey:         "groq-key",
		GroqEndpoint:       groqScore.Server.URL,
	}, slog.New(slog.NewTextHandler(io.Discard, nil)))

	eval, err := voice.ScoreInterview(context.Background(), fx.Resumes[0].Text, fx.Transcripts[1].Turns)
	require.NoError(t, err)
	require.Equal(t, 1, eval.OverallScore)
	require.Equal(t, 10, eval.QuestionNotes[0].Score)
	require.Equal(t, 1, groqScore.Calls())
}

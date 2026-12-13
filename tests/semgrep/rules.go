package semgreptest

import (
	"context"
	"crypto/tls"
	"fmt"
	"log/slog"
	"net/http"
	"os/exec"
	"time"
)

func badExamples(ctx context.Context, logger *slog.Logger) {
	// ruleid: intraview-no-insecure-tls-go
	_ = &tls.Config{InsecureSkipVerify: true}

	// ruleid: intraview-no-shell-exec-go
	_ = exec.Command("sh", "-c", "echo hi")

	// ruleid: intraview-http-client-must-have-timeout-go
	_ = &http.Client{}

	// ruleid: intraview-no-pii-in-logs-go
	logger.InfoContext(ctx, "bad", "extracted_text", "secret resume")

	// ruleid: intraview-no-direct-llm-outside-adapter-go
	_ = "https://openrouter.ai/api/v1/chat/completions"
}

func goodExamples(ctx context.Context, logger *slog.Logger) {
	// ok: intraview-no-insecure-tls-go
	_ = &tls.Config{MinVersion: tls.VersionTLS12}

	// ok: intraview-http-client-must-have-timeout-go
	_ = &http.Client{Timeout: 10 * time.Second}

	// ok: intraview-no-pii-in-logs-go
	logger.InfoContext(ctx, "ok", "resume_id", fmt.Sprintf("r-%d", 1))
}

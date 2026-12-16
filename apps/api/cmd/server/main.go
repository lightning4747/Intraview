package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"

	"github.com/bow/intraview/apps/api/internal/application"
	"github.com/bow/intraview/apps/api/internal/infrastructure/docworker"
	"github.com/bow/intraview/apps/api/internal/infrastructure/livekit"
	"github.com/bow/intraview/apps/api/internal/infrastructure/llm"
	"github.com/bow/intraview/apps/api/internal/infrastructure/postgres"
	"github.com/bow/intraview/apps/api/internal/infrastructure/queue"
	"github.com/bow/intraview/apps/api/internal/infrastructure/security"
	"github.com/bow/intraview/apps/api/internal/infrastructure/telemetry"
	"github.com/bow/intraview/apps/api/internal/infrastructure/turnstile"
	interfaceshttp "github.com/bow/intraview/apps/api/internal/interfaces/http"
)

type readinessChecker struct {
	ping   func(context.Context) error
	secret string
}

func (r readinessChecker) CheckReady(ctx context.Context) error {
	if r.secret == "" {
		return errors.New("missing internal hmac secret")
	}
	return r.ping(ctx)
}

func main() {
	logger := telemetry.NewLogger(slog.LevelInfo)
	slog.SetDefault(logger)

	if err := run(logger); err != nil {
		logger.Error("server exited with error", "error", err.Error())
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	internalHMACSecret := strings.TrimSpace(os.Getenv("INTERNAL_HMAC_SECRET"))
	if internalHMACSecret == "" {
		return errors.New("INTERNAL_HMAC_SECRET is required and must not be empty")
	}
	databaseURL := strings.TrimSpace(os.Getenv("DATABASE_URL"))
	if databaseURL == "" {
		return errors.New("DATABASE_URL is required")
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	tel, err := telemetry.Setup(ctx, os.Getenv("OTEL_SERVICE_NAME"), os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT"))
	if err != nil {
		return err
	}
	defer func() {
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = tel.Shutdown(shutCtx)
	}()

	pool, err := postgres.NewPool(ctx, databaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	store := postgres.NewStore(pool)

	nonVoiceLLMClient := llm.NewNonVoiceClient(llm.Config{
		OpenRouterAPIKey: os.Getenv("OPENROUTER_API_KEY"),
		OpenRouterModel:  os.Getenv("OPENROUTER_MODEL"),
	}, logger)
	voiceLLMClient := llm.NewClient(llm.Config{
		OpenRouterAPIKey: os.Getenv("OPENROUTER_API_KEY"),
		OpenRouterModel:  os.Getenv("OPENROUTER_MODEL"),
		GroqAPIKey:       os.Getenv("GROQ_API_KEY"),
		GroqModel:        os.Getenv("GROQ_MODEL"),
	}, logger)

	lkHost := envOr("LIVEKIT_URL", os.Getenv("LIVEKIT_HOST"))
	lkClient := livekit.NewClient(livekit.Config{
		Host:      lkHost,
		APIKey:    os.Getenv("LIVEKIT_API_KEY"),
		APISecret: os.Getenv("LIVEKIT_API_SECRET"),
		AgentName: os.Getenv("LIVEKIT_AGENT_NAME"),
	})

	workerURL := envOr("WORKER_URL", "http://localhost:8000")
	workerClient := docworker.NewClient(workerURL, internalHMACSecret, nil)

	turnstileClient := turnstile.NewClient(
		os.Getenv("TURNSTILE_SECRET"),
		envBool("TURNSTILE_TEST_MODE", false),
		"",
		nil,
	)

	hasher := security.NewArgon2Hasher(2)
	limiter := security.NewInMemoryRateLimiter()

	appCfg := loadAppConfig()

	workers := queue.RegisterWorkers(store, store.Queries(), nonVoiceLLMClient, voiceLLMClient, logger)
	directDB := envBool("DATABASE_DIRECT", true)
	riverClient, err := queue.NewRiverClient(ctx, pool, directDB, workers, logger)
	if err != nil {
		return err
	}
	store.SetRiverClient(riverClient)

	if err := riverClient.Start(ctx); err != nil {
		return err
	}

	authSvc := application.NewAuthService(store, hasher, turnstileClient, limiter, appCfg)
	resumeSvc := application.NewResumeService(store, workerClient, appCfg)
	jobSvc := application.NewJobService(store, appCfg)
	interviewSvc := application.NewInterviewService(store, lkClient, workerClient, voiceLLMClient, appCfg)

	var draining atomic.Bool

	router, _ := interfaceshttp.NewRouter(interfaceshttp.Dependencies{
		Auth:            authSvc,
		Resumes:         resumeSvc,
		Jobs:            jobSvc,
		Interviews:      interviewSvc,
		Readiness:       readinessChecker{ping: store.Ping, secret: internalHMACSecret},
		LiveKitWebhooks: lkClient,
		RateLimiter:     limiter,
		IsDraining:      draining.Load,
		Config: interfaceshttp.Config{
			AllowedOrigins:     splitCSV(os.Getenv("ALLOWED_ORIGINS")),
			ProxySharedSecret:  os.Getenv("PROXY_SHARED_SECRET"),
			InternalHMACSecret: internalHMACSecret,
			LiveKitHost:        lkClient.WSURL(),
			CookieSecure:       envBool("COOKIE_SECURE", false),
			MaxResumeBytes:     appCfg.MaxResumeBytes,
		},
	})

	port := envOr("PORT", "8080")
	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           otelhttp.NewHandler(router, "intraview-api"),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("http server listening", "port", port)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		if err != nil {
			return err
		}
	case <-ctx.Done():
		logger.Info("shutdown signal received, draining")
	}

	draining.Store(true)

	httpDrainCtx, cancelHTTP := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelHTTP()
	if err := srv.Shutdown(httpDrainCtx); err != nil {
		logger.Error("http server shutdown error", "error", err.Error())
	}

	riverStopCtx, cancelRiver := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelRiver()
	if err := riverClient.Stop(riverStopCtx); err != nil {
		logger.Error("river client stop error", "error", err.Error())
	}

	return nil
}

func loadAppConfig() application.Config {
	cfg := application.DefaultConfig()
	cfg.KillSwitches.DisableSignups = envBool("DISABLE_SIGNUPS", false)
	cfg.KillSwitches.DisableInterviews = envBool("DISABLE_INTERVIEWS", false)
	cfg.KillSwitches.DisableLLMJobs = envBool("DISABLE_LLM_JOBS", false)
	cfg.DailyCaps.Signups = envNonNegInt("DAILY_SIGNUP_CAP", cfg.DailyCaps.Signups)
	cfg.DailyCaps.Roasts = envNonNegInt("DAILY_ROAST_CAP", cfg.DailyCaps.Roasts)
	cfg.DailyCaps.Improves = envNonNegInt("DAILY_IMPROVE_CAP", cfg.DailyCaps.Improves)
	cfg.DailyCaps.Interviews = envNonNegInt("DAILY_INTERVIEW_CAP", cfg.DailyCaps.Interviews)
	return cfg
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func envBool(key string, fallback bool) bool {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return fallback
	}
	return b
}

func envNonNegInt(key string, fallback int) int {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 {
		return fallback
	}
	return n
}

func splitCSV(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

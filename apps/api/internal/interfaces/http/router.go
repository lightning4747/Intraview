package http

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"

	"github.com/bow/intraview/apps/api/internal/application"
	"github.com/bow/intraview/apps/api/internal/domain"
)

// Config holds HTTP interface and security middleware settings.
type Config struct {
	AllowedOrigins     []string
	ProxySharedSecret  string
	InternalHMACSecret string
	LiveKitHost        string
	CookieSecure       bool
	MaxResumeBytes     int64
	Now                func() time.Time
}

// ReadinessChecker verifies database connectivity and required secrets.
type ReadinessChecker interface {
	CheckReady(ctx context.Context) error
}

// LiveKitWebhookEvent represents a verified LiveKit webhook payload.
type LiveKitWebhookEvent = domain.LiveKitWebhookEvent

// LiveKitWebhookVerifier authenticates and parses an incoming LiveKit webhook request.
type LiveKitWebhookVerifier interface {
	VerifyWebhook(r *http.Request) (LiveKitWebhookEvent, error)
}

// Dependencies bundles all services and adapters needed by the HTTP router.
type Dependencies struct {
	Auth            *application.AuthService
	Resumes         *application.ResumeService
	Jobs            *application.JobService
	Interviews      *application.InterviewService
	Readiness       ReadinessChecker
	LiveKitWebhooks LiveKitWebhookVerifier
	RateLimiter     domain.RateLimiter
	IsDraining      func() bool
	Config          Config
}

// NewRouter constructs the HTTP handler and Huma API with all routes and security middleware.
func NewRouter(deps Dependencies) (http.Handler, huma.API) {
	mux := http.NewServeMux()

	humaCfg := huma.DefaultConfig("Intraview API", "1.0.0")
	humaCfg.Info.Description = "AI Interviewer and Resume Platform API"
	api := humago.New(mux, humaCfg)

	registerSystemRoutes(mux, api, deps)
	registerAuthRoutes(api, deps)
	registerResumeRoutes(api, deps)
	registerJobRoutes(api, deps)
	registerInterviewRoutes(api, deps)
	registerInternalRoutes(api, deps)

	var handler http.Handler = mux
	handler = MaxResumeBodyMiddleware(deps.Config.MaxResumeBytes, handler)
	handler = HMACAuthMiddleware(deps.Config.InternalHMACSecret, deps.Config.Now, handler)
	handler = SessionAuthMiddleware(deps.Auth, handler)
	handler = CSRFOriginCheck(deps.Config.AllowedOrigins, handler)
	handler = ClientIPMiddleware(deps.Config.ProxySharedSecret, handler)
	handler = ProxySecretMiddleware(deps.Config.ProxySharedSecret, handler)
	handler = SecurityHeaders(deps.Config.LiveKitHost, deps.Config.CookieSecure, handler)

	return handler, api
}

// GenerateOpenAPI returns the Huma-generated OpenAPI 3.1 specification as indented JSON.
func GenerateOpenAPI(deps Dependencies) ([]byte, error) {
	_, api := NewRouter(deps)
	return json.MarshalIndent(api.OpenAPI(), "", "  ")
}

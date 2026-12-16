package http

import (
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/bow/intraview/apps/api/internal/domain"
)

type statusErrorWithHeaders struct {
	huma.StatusError
	headers http.Header
}

func (e statusErrorWithHeaders) GetHeaders() http.Header {
	return e.headers
}

func (e statusErrorWithHeaders) Unwrap() error {
	return e.StatusError
}

// MapDomainError translates domain sentinel errors into Huma HTTP status errors
// without leaking internal error details on 500s.
func MapDomainError(err error) huma.StatusError {
	if err == nil {
		return nil
	}

	var statusErr huma.StatusError
	if errors.As(err, &statusErr) {
		return statusErr
	}

	switch {
	case errors.Is(err, domain.ErrUnauthorized),
		errors.Is(err, domain.ErrInvalidCredentials):
		return huma.NewError(http.StatusUnauthorized, err.Error())
	case errors.Is(err, domain.ErrInsufficientCredits):
		return huma.NewError(http.StatusPaymentRequired, err.Error())
	case errors.Is(err, domain.ErrNotFound):
		return huma.NewError(http.StatusNotFound, err.Error())
	case errors.Is(err, domain.ErrEmailTaken),
		errors.Is(err, domain.ErrInvalidTransition),
		errors.Is(err, domain.ErrIdempotencyPending):
		return huma.NewError(http.StatusConflict, err.Error())
	case errors.Is(err, domain.ErrIdempotencyConflict):
		return huma.NewError(http.StatusUnprocessableEntity, err.Error())
	case errors.Is(err, domain.ErrValidation),
		errors.Is(err, domain.ErrDisposableEmail),
		errors.Is(err, domain.ErrTurnstileFailed):
		return huma.NewError(http.StatusBadRequest, err.Error())
	case errors.Is(err, domain.ErrTooManyRequests),
		errors.Is(err, domain.ErrRateLimited),
		errors.Is(err, domain.ErrDailyCapReached):
		headers := make(http.Header)
		headers.Set("Retry-After", "60")
		return statusErrorWithHeaders{
			StatusError: huma.NewError(http.StatusTooManyRequests, err.Error()),
			headers:     headers,
		}
	case errors.Is(err, domain.ErrKillSwitchActive):
		return huma.NewError(http.StatusServiceUnavailable, err.Error())
	default:
		return huma.NewError(http.StatusInternalServerError, "internal server error")
	}
}

func enforceUserRateLimit(limiter domain.RateLimiter, action, userID string, limit int, window time.Duration) error {
	if limiter == nil {
		return nil
	}
	if !limiter.Allow("user:"+action+":"+userID, limit, window) {
		return MapDomainError(domain.ErrRateLimited)
	}
	return nil
}

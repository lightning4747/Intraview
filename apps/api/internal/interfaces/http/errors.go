package http

import (
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/bow/intraview/apps/api/internal/domain"
)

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
		return huma.NewError(http.StatusTooManyRequests, err.Error())
	case errors.Is(err, domain.ErrKillSwitchActive):
		return huma.NewError(http.StatusServiceUnavailable, err.Error())
	default:
		return huma.NewError(http.StatusInternalServerError, "internal server error")
	}
}

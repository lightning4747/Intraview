package domain

import "errors"

var (
	ErrInsufficientCredits = errors.New("insufficient credits")
	ErrDailyCapReached     = errors.New("daily usage cap reached")
	ErrIdempotencyConflict = errors.New("idempotency key reused with different request")
	ErrIdempotencyPending  = errors.New("idempotency request is still in progress")
	ErrInvalidTransition   = errors.New("invalid state transition")
	ErrKillSwitchActive    = errors.New("feature temporarily disabled")
	ErrUnauthorized        = errors.New("unauthorized")
	ErrNotFound            = errors.New("resource not found")
	ErrValidation          = errors.New("validation failed")
	ErrDisposableEmail     = errors.New("disposable email addresses are not allowed")
	ErrTooManyRequests     = errors.New("server busy, try again")
	ErrRateLimited         = errors.New("rate limit exceeded")
	ErrInvalidCredentials  = errors.New("invalid email or password")
	ErrEmailTaken          = errors.New("email already registered")
	ErrTurnstileFailed     = errors.New("bot verification failed")
)

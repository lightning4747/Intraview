package application

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/bow/intraview/apps/api/internal/domain"
)

type AuthService struct {
	store     domain.Store
	hasher    domain.PasswordHasher
	turnstile domain.TurnstileVerifier
	limiter   domain.RateLimiter
	cfg       Config
}

func NewAuthService(
	store domain.Store,
	hasher domain.PasswordHasher,
	turnstile domain.TurnstileVerifier,
	limiter domain.RateLimiter,
	cfg Config,
) *AuthService {
	return &AuthService{
		store:     store,
		hasher:    hasher,
		turnstile: turnstile,
		limiter:   limiter,
		cfg:       cfg,
	}
}

type AuthResult struct {
	User         domain.User
	SessionToken string
	ExpiresAt    time.Time
}

func HashSessionToken(rawToken string) []byte {
	sum := sha256.Sum256([]byte(rawToken))
	return sum[:]
}

func generateSessionToken() (string, []byte, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", nil, err
	}
	raw := base64.RawURLEncoding.EncodeToString(buf)
	return raw, HashSessionToken(raw), nil
}

func (s *AuthService) Register(ctx context.Context, email, password, turnstileToken, remoteIP string) (AuthResult, error) {
	if s.cfg.KillSwitches.DisableSignups {
		return AuthResult{}, domain.ErrKillSwitchActive
	}
	if !s.limiter.Allow("reg:ip:"+remoteIP, 3, time.Hour) {
		return AuthResult{}, domain.ErrRateLimited
	}
	normEmail, err := domain.NormalizeEmail(email)
	if err != nil {
		return AuthResult{}, err
	}
	if !s.limiter.Allow("reg:email:"+normEmail, 3, time.Hour) {
		return AuthResult{}, domain.ErrRateLimited
	}
	if domain.IsDisposableEmail(normEmail) {
		return AuthResult{}, domain.ErrDisposableEmail
	}
	if len(password) < 10 || len(password) > 128 {
		return AuthResult{}, fmt.Errorf("%w: password must be 10-128 characters", domain.ErrValidation)
	}
	if err := s.turnstile.Verify(ctx, turnstileToken, remoteIP); err != nil {
		return AuthResult{}, err
	}

	hash, err := s.hasher.Hash(ctx, password)
	if err != nil {
		return AuthResult{}, err
	}

	createFreshUser := func(tx domain.Tx) (domain.User, error) {
		u, err := tx.CreateUser(ctx, domain.User{
			ID:            uuid.NewString(),
			Email:         normEmail,
			PasswordHash:  hash,
			CreditBalance: domain.StartingCredits,
		})
		if err != nil {
			return domain.User{}, err
		}
		if _, err := tx.InsertCreditLedger(
			ctx,
			uuid.NewString(),
			&u.ID,
			domain.StartingCredits,
			domain.LedgerKindGrant,
			u.ID,
			"initial signup grant",
		); err != nil {
			return domain.User{}, err
		}
		return u, nil
	}

	var createdUser domain.User
	err = s.store.WithinTx(ctx, func(tx domain.Tx) error {
		if _, err := tx.IncrementDailyUsageIfUnderCap(ctx, "signup", s.cfg.DailyCaps.Signups); err != nil {
			return err
		}

		existing, err := tx.GetUserByEmailIncludingDeletedForUpdate(ctx, normEmail)
		switch {
		case errors.Is(err, domain.ErrNotFound):
			createdUser, err = createFreshUser(tx)
			return err
		case err != nil:
			return err
		case existing.DeletedAt == nil:
			return domain.ErrEmailTaken
		case !existing.DeletedAt.Before(s.cfg.now().UTC().Add(-30 * 24 * time.Hour)):
			// Soft-deleted within the 30-day retention window: restore with 0 credits and no grant row.
			createdUser, err = tx.RestoreSoftDeletedUser(ctx, existing.ID, hash)
			return err
		default:
			// Soft-deleted more than 30 days ago (daily cleanup hasn't swept yet): hard-delete and grant fresh credits.
			if err := tx.HardDeleteUser(ctx, existing.ID); err != nil {
				return err
			}
			createdUser, err = createFreshUser(tx)
			return err
		}
	})
	if err != nil {
		return AuthResult{}, err
	}

	return s.createSessionForUser(ctx, createdUser)
}

func (s *AuthService) Login(ctx context.Context, email, password, turnstileToken, remoteIP string) (AuthResult, error) {
	if !s.limiter.Allow("login:ip:"+remoteIP, 10, 10*time.Minute) {
		return AuthResult{}, domain.ErrRateLimited
	}
	normEmail, err := domain.NormalizeEmail(email)
	if err != nil {
		return AuthResult{}, domain.ErrInvalidCredentials
	}
	if !s.limiter.Allow("login:email:"+normEmail, 10, 10*time.Minute) {
		return AuthResult{}, domain.ErrRateLimited
	}
	if err := s.turnstile.Verify(ctx, turnstileToken, remoteIP); err != nil {
		return AuthResult{}, err
	}

	user, err := s.store.GetUserByEmail(ctx, normEmail)
	if err != nil {
		return AuthResult{}, domain.ErrInvalidCredentials
	}
	ok, err := s.hasher.Verify(ctx, password, user.PasswordHash)
	if err != nil {
		return AuthResult{}, err
	}
	if !ok {
		return AuthResult{}, domain.ErrInvalidCredentials
	}

	return s.createSessionForUser(ctx, user)
}

func (s *AuthService) createSessionForUser(ctx context.Context, user domain.User) (AuthResult, error) {
	raw, hash, err := generateSessionToken()
	if err != nil {
		return AuthResult{}, err
	}
	now := time.Now().UTC()
	exp := now.Add(s.cfg.SessionTTL)
	if err := s.store.CreateSession(ctx, domain.Session{
		TokenHash:  hash,
		UserID:     user.ID,
		ExpiresAt:  exp,
		LastSeenAt: now,
	}); err != nil {
		return AuthResult{}, err
	}
	return AuthResult{
		User:         user,
		SessionToken: raw,
		ExpiresAt:    exp,
	}, nil
}

func (s *AuthService) AuthenticateSession(ctx context.Context, rawToken string) (domain.User, error) {
	if rawToken == "" {
		return domain.User{}, domain.ErrUnauthorized
	}
	hash := HashSessionToken(rawToken)
	sess, user, err := s.store.GetSessionWithUser(ctx, hash)
	if err != nil {
		return domain.User{}, domain.ErrUnauthorized
	}
	now := time.Now().UTC()
	if !sess.ExpiresAt.After(now) {
		return domain.User{}, domain.ErrUnauthorized
	}
	if now.Sub(sess.LastSeenAt) >= s.cfg.SessionTouchThreshold {
		// Best-effort sliding refresh; auth already succeeded.
		_ = s.store.TouchSession(ctx, hash, now.Add(s.cfg.SessionTTL), now)
	}
	return user, nil
}

func (s *AuthService) Logout(ctx context.Context, rawToken string) error {
	if rawToken == "" {
		return nil
	}
	return s.store.DeleteSession(ctx, HashSessionToken(rawToken))
}

func (s *AuthService) DeleteMe(ctx context.Context, userID string) error {
	return s.store.DeleteUser(ctx, userID)
}

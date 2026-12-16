package http

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/bow/intraview/apps/api/internal/domain"
)

type UserDTO struct {
	ID            string    `json:"id"`
	Email         string    `json:"email"`
	CreditBalance int       `json:"creditBalance"`
	CreatedAt     time.Time `json:"createdAt"`
}

func toUserDTO(u domain.User) UserDTO {
	return UserDTO{
		ID:            u.ID,
		Email:         u.Email,
		CreditBalance: u.CreditBalance,
		CreatedAt:     u.CreatedAt,
	}
}

func buildSessionCookie(token string, expires time.Time, secure bool) string {
	c := &http.Cookie{
		Name:     SessionCookieName,
		Value:    token,
		Path:     "/",
		Expires:  expires,
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	}
	return c.String()
}

func buildClearSessionCookie(secure bool) string {
	c := &http.Cookie{
		Name:     SessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		Expires:  time.Unix(0, 0).UTC(),
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	}
	return c.String()
}

type authCredentialsInput struct {
	Body struct {
		Email          string `json:"email" format:"email" doc:"User email address"`
		Password       string `json:"password" minLength:"10" maxLength:"128" doc:"Account password"`
		TurnstileToken string `json:"turnstileToken" doc:"Cloudflare Turnstile verification token"`
	}
}

type authResponse struct {
	SetCookie string `header:"Set-Cookie"`
	Body      struct {
		User UserDTO `json:"user"`
	}
}

type logoutInput struct {
	SessionCookie string `cookie:"intraview_session"`
}

type logoutResponse struct {
	SetCookie string `header:"Set-Cookie"`
	Body      struct {
		OK bool `json:"ok"`
	}
}

type meResponse struct {
	Body struct {
		User UserDTO `json:"user"`
	}
}

type deleteMeResponse struct {
	SetCookie string `header:"Set-Cookie"`
	Body      struct {
		Deleted bool `json:"deleted"`
	}
}

func registerAuthRoutes(api huma.API, deps Dependencies) {
	huma.Register(api, huma.Operation{
		OperationID:   "post-auth-register",
		Method:        http.MethodPost,
		Path:          "/api/v1/auth/register",
		Summary:       "Register a new account",
		DefaultStatus: http.StatusCreated,
		Tags:          []string{"Auth"},
	}, func(ctx context.Context, input *authCredentialsInput) (*authResponse, error) {
		if deps.Auth == nil {
			return nil, huma.NewError(http.StatusInternalServerError, "auth service unavailable")
		}
		res, err := deps.Auth.Register(
			ctx,
			input.Body.Email,
			input.Body.Password,
			input.Body.TurnstileToken,
			clientIPFromContext(ctx),
		)
		if err != nil {
			return nil, MapDomainError(err)
		}
		resp := &authResponse{
			SetCookie: buildSessionCookie(res.SessionToken, res.ExpiresAt, deps.Config.CookieSecure),
		}
		resp.Body.User = toUserDTO(res.User)
		return resp, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "post-auth-login",
		Method:      http.MethodPost,
		Path:        "/api/v1/auth/login",
		Summary:     "Log in with email and password",
		Tags:        []string{"Auth"},
	}, func(ctx context.Context, input *authCredentialsInput) (*authResponse, error) {
		if deps.Auth == nil {
			return nil, huma.NewError(http.StatusInternalServerError, "auth service unavailable")
		}
		res, err := deps.Auth.Login(
			ctx,
			input.Body.Email,
			input.Body.Password,
			input.Body.TurnstileToken,
			clientIPFromContext(ctx),
		)
		if err != nil {
			return nil, MapDomainError(err)
		}
		resp := &authResponse{
			SetCookie: buildSessionCookie(res.SessionToken, res.ExpiresAt, deps.Config.CookieSecure),
		}
		resp.Body.User = toUserDTO(res.User)
		return resp, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "post-auth-logout",
		Method:      http.MethodPost,
		Path:        "/api/v1/auth/logout",
		Summary:     "Log out current session",
		Tags:        []string{"Auth"},
	}, func(ctx context.Context, input *logoutInput) (*logoutResponse, error) {
		if deps.Auth != nil && input.SessionCookie != "" {
			_ = deps.Auth.Logout(ctx, input.SessionCookie)
		}
		resp := &logoutResponse{
			SetCookie: buildClearSessionCookie(deps.Config.CookieSecure),
		}
		resp.Body.OK = true
		return resp, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get-me",
		Method:      http.MethodGet,
		Path:        "/api/v1/me",
		Summary:     "Get current authenticated user",
		Tags:        []string{"Auth"},
	}, func(ctx context.Context, _ *struct{}) (*meResponse, error) {
		user, ok := userFromContext(ctx)
		if !ok {
			return nil, MapDomainError(domain.ErrUnauthorized)
		}
		resp := &meResponse{}
		resp.Body.User = toUserDTO(user)
		return resp, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "delete-me",
		Method:      http.MethodDelete,
		Path:        "/api/v1/me",
		Summary:     "Delete current user and all PII",
		Tags:        []string{"Auth"},
	}, func(ctx context.Context, _ *struct{}) (*deleteMeResponse, error) {
		user, ok := userFromContext(ctx)
		if !ok {
			return nil, MapDomainError(domain.ErrUnauthorized)
		}
		if err := enforceUserRateLimit(deps.RateLimiter, "delete_me", user.ID, 3, time.Minute); err != nil {
			return nil, err
		}
		if deps.Auth == nil {
			return nil, huma.NewError(http.StatusInternalServerError, "auth service unavailable")
		}
		if err := deps.Auth.DeleteMe(ctx, user.ID); err != nil {
			return nil, MapDomainError(err)
		}
		resp := &deleteMeResponse{
			SetCookie: buildClearSessionCookie(deps.Config.CookieSecure),
		}
		resp.Body.Deleted = true
		return resp, nil
	})
}

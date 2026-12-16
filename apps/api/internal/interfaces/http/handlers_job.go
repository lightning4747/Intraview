package http

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/bow/intraview/apps/api/internal/domain"
)

type JobDTO struct {
	ID            string          `json:"id"`
	ResumeID      string          `json:"resumeId"`
	ActionType    string          `json:"actionType"`
	Status        string          `json:"status"`
	ModelUsed     string          `json:"modelUsed,omitempty"`
	ResultPayload json.RawMessage `json:"resultPayload,omitempty"`
	ErrorMessage  string          `json:"errorMessage,omitempty"`
	CreatedAt     time.Time       `json:"createdAt"`
	CompletedAt   *time.Time      `json:"completedAt,omitempty"`
}

func toJobDTO(j domain.Job) JobDTO {
	var payload json.RawMessage
	if len(j.ResultPayload) > 0 {
		payload = json.RawMessage(j.ResultPayload)
	}
	return JobDTO{
		ID:            j.ID,
		ResumeID:      j.ResumeID,
		ActionType:    string(j.ActionType),
		Status:        string(j.Status),
		ModelUsed:     j.ModelUsed,
		ResultPayload: payload,
		ErrorMessage:  j.ErrorMessage,
		CreatedAt:     j.CreatedAt,
		CompletedAt:   j.CompletedAt,
	}
}

type roastResumeInput struct {
	ID             string `path:"id" doc:"Resume ID"`
	IdempotencyKey string `header:"Idempotency-Key" required:"true" minLength:"1" doc:"Idempotency key"`
}

type improveResumeInput struct {
	ID             string `path:"id" doc:"Resume ID"`
	IdempotencyKey string `header:"Idempotency-Key" required:"true" minLength:"1" doc:"Idempotency key"`
}

type enqueueJobResponse struct {
	Body struct {
		JobID string `json:"jobId"`
	}
}

type getJobInput struct {
	ID string `path:"id" doc:"Job ID"`
}

type jobResponse struct {
	Body struct {
		Job JobDTO `json:"job"`
	}
}

func registerJobRoutes(api huma.API, deps Dependencies) {
	huma.Register(api, huma.Operation{
		OperationID:   "post-resume-roast",
		Method:        http.MethodPost,
		Path:          "/api/v1/resumes/{id}/roast",
		Summary:       "Enqueue an async resume roast job",
		DefaultStatus: http.StatusAccepted,
		Tags:          []string{"Jobs"},
	}, func(ctx context.Context, input *roastResumeInput) (*enqueueJobResponse, error) {
		user, ok := userFromContext(ctx)
		if !ok {
			return nil, MapDomainError(domain.ErrUnauthorized)
		}
		if err := enforceUserRateLimit(deps.RateLimiter, "roast", user.ID, 10, time.Minute); err != nil {
			return nil, err
		}
		if strings.TrimSpace(input.IdempotencyKey) == "" {
			return nil, huma.NewError(http.StatusBadRequest, "Idempotency-Key header is required")
		}
		if deps.Jobs == nil {
			return nil, huma.NewError(http.StatusInternalServerError, "job service unavailable")
		}

		res, _, err := deps.Jobs.Enqueue(
			ctx,
			user.ID,
			input.ID,
			domain.ActionRoast,
			input.IdempotencyKey,
			traceparentFromContext(ctx),
		)
		if err != nil {
			return nil, MapDomainError(err)
		}
		resp := &enqueueJobResponse{}
		resp.Body.JobID = res.JobID
		return resp, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "post-resume-improve",
		Method:        http.MethodPost,
		Path:          "/api/v1/resumes/{id}/improve",
		Summary:       "Enqueue an async resume improvement job",
		DefaultStatus: http.StatusAccepted,
		Tags:          []string{"Jobs"},
	}, func(ctx context.Context, input *improveResumeInput) (*enqueueJobResponse, error) {
		user, ok := userFromContext(ctx)
		if !ok {
			return nil, MapDomainError(domain.ErrUnauthorized)
		}
		if err := enforceUserRateLimit(deps.RateLimiter, "improve", user.ID, 10, time.Minute); err != nil {
			return nil, err
		}
		if strings.TrimSpace(input.IdempotencyKey) == "" {
			return nil, huma.NewError(http.StatusBadRequest, "Idempotency-Key header is required")
		}
		if deps.Jobs == nil {
			return nil, huma.NewError(http.StatusInternalServerError, "job service unavailable")
		}

		res, _, err := deps.Jobs.Enqueue(
			ctx,
			user.ID,
			input.ID,
			domain.ActionImprove,
			input.IdempotencyKey,
			traceparentFromContext(ctx),
		)
		if err != nil {
			return nil, MapDomainError(err)
		}
		resp := &enqueueJobResponse{}
		resp.Body.JobID = res.JobID
		return resp, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get-job",
		Method:      http.MethodGet,
		Path:        "/api/v1/jobs/{id}",
		Summary:     "Get async job status and result",
		Tags:        []string{"Jobs"},
	}, func(ctx context.Context, input *getJobInput) (*jobResponse, error) {
		user, ok := userFromContext(ctx)
		if !ok {
			return nil, MapDomainError(domain.ErrUnauthorized)
		}
		if deps.Jobs == nil {
			return nil, huma.NewError(http.StatusInternalServerError, "job service unavailable")
		}
		job, err := deps.Jobs.Get(ctx, input.ID, user.ID)
		if err != nil {
			return nil, MapDomainError(err)
		}
		resp := &jobResponse{}
		resp.Body.Job = toJobDTO(job)
		return resp, nil
	})
}

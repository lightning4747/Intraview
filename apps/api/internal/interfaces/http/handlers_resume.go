package http

import (
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/bow/intraview/apps/api/internal/domain"
)

type ResumeDTO struct {
	ID            string          `json:"id"`
	Title         string          `json:"title"`
	ExtractedText string          `json:"extractedText"`
	ContentSHA256 string          `json:"contentSha256"`
	CreatedAt     time.Time       `json:"createdAt"`
	ExpiresAt     time.Time       `json:"expiresAt"`
	LatestRoast   json.RawMessage `json:"latestRoast,omitempty"`
	LatestImprove json.RawMessage `json:"latestImprove,omitempty"`
}

func toResumeDTO(r domain.Resume) ResumeDTO {
	var latestRoast, latestImprove json.RawMessage
	if len(r.LatestRoast) > 0 {
		latestRoast = json.RawMessage(r.LatestRoast)
	}
	if len(r.LatestImprove) > 0 {
		latestImprove = json.RawMessage(r.LatestImprove)
	}
	return ResumeDTO{
		ID:            r.ID,
		Title:         r.Title,
		ExtractedText: r.ExtractedText,
		ContentSHA256: r.ContentSHA256,
		CreatedAt:     r.CreatedAt,
		ExpiresAt:     r.ExpiresAt,
		LatestRoast:   latestRoast,
		LatestImprove: latestImprove,
	}
}

type uploadResumeInput struct {
	RawBody multipart.Form
}

type resumeResponse struct {
	Body struct {
		Resume ResumeDTO `json:"resume"`
	}
}

type listResumesResponse struct {
	Body struct {
		Resumes []ResumeDTO `json:"resumes"`
	}
}

type getResumeInput struct {
	ID string `path:"id" doc:"Resume ID"`
}

func registerResumeRoutes(api huma.API, deps Dependencies) {
	maxBytes := deps.Config.MaxResumeBytes
	if maxBytes <= 0 {
		maxBytes = 5 << 20 // 5 MiB
	}

	huma.Register(api, huma.Operation{
		OperationID:   "post-resumes",
		Method:        http.MethodPost,
		Path:          "/api/v1/resumes",
		Summary:       "Upload and parse a resume (PDF or DOCX, max 5 MB)",
		DefaultStatus: http.StatusCreated,
		MaxBodyBytes:  maxBytes + (64 << 10),
		Tags:          []string{"Resumes"},
	}, func(ctx context.Context, input *uploadResumeInput) (*resumeResponse, error) {
		if input != nil {
			defer input.RawBody.RemoveAll()
		}
		user, ok := userFromContext(ctx)
		if !ok {
			return nil, MapDomainError(domain.ErrUnauthorized)
		}
		if err := enforceUserRateLimit(deps.RateLimiter, "resume_upload", user.ID, 10, time.Minute); err != nil {
			return nil, err
		}
		if deps.Resumes == nil {
			return nil, huma.NewError(http.StatusInternalServerError, "resume service unavailable")
		}

		files := input.RawBody.File["file"]
		if len(files) == 0 {
			return nil, huma.NewError(http.StatusBadRequest, "missing multipart field 'file'")
		}
		fh := files[0]
		if fh.Size > maxBytes {
			return nil, huma.NewError(http.StatusRequestEntityTooLarge, "resume file exceeds 5 MB limit")
		}

		f, err := fh.Open()
		if err != nil {
			return nil, huma.NewError(http.StatusBadRequest, "failed to open uploaded file")
		}
		defer f.Close()

		data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
		if err != nil {
			return nil, huma.NewError(http.StatusBadRequest, "failed to read uploaded file")
		}
		if int64(len(data)) > maxBytes {
			return nil, huma.NewError(http.StatusRequestEntityTooLarge, "resume file exceeds 5 MB limit")
		}

		resume, err := deps.Resumes.Upload(ctx, user.ID, fh.Filename, data)
		if err != nil {
			return nil, MapDomainError(err)
		}
		resp := &resumeResponse{}
		resp.Body.Resume = toResumeDTO(resume)
		return resp, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "list-resumes",
		Method:      http.MethodGet,
		Path:        "/api/v1/resumes",
		Summary:     "List resumes for current user",
		Tags:        []string{"Resumes"},
	}, func(ctx context.Context, _ *struct{}) (*listResumesResponse, error) {
		user, ok := userFromContext(ctx)
		if !ok {
			return nil, MapDomainError(domain.ErrUnauthorized)
		}
		if deps.Resumes == nil {
			return nil, huma.NewError(http.StatusInternalServerError, "resume service unavailable")
		}
		resumes, err := deps.Resumes.List(ctx, user.ID)
		if err != nil {
			return nil, MapDomainError(err)
		}
		out := make([]ResumeDTO, 0, len(resumes))
		for _, r := range resumes {
			out = append(out, toResumeDTO(r))
		}
		resp := &listResumesResponse{}
		resp.Body.Resumes = out
		return resp, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get-resume",
		Method:      http.MethodGet,
		Path:        "/api/v1/resumes/{id}",
		Summary:     "Get resume by ID",
		Tags:        []string{"Resumes"},
	}, func(ctx context.Context, input *getResumeInput) (*resumeResponse, error) {
		user, ok := userFromContext(ctx)
		if !ok {
			return nil, MapDomainError(domain.ErrUnauthorized)
		}
		if deps.Resumes == nil {
			return nil, huma.NewError(http.StatusInternalServerError, "resume service unavailable")
		}
		resume, err := deps.Resumes.Get(ctx, input.ID, user.ID)
		if err != nil {
			return nil, MapDomainError(err)
		}
		resp := &resumeResponse{}
		resp.Body.Resume = toResumeDTO(resume)
		return resp, nil
	})
}

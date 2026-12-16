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

type InterviewDTO struct {
	ID               string          `json:"id"`
	ResumeID         string          `json:"resumeId"`
	LiveKitRoomName  string          `json:"livekitRoomName"`
	Status           string          `json:"status"`
	Transcript       json.RawMessage `json:"transcript,omitempty"`
	EvaluationScores json.RawMessage `json:"evaluationScores,omitempty"`
	AnswerCount      int             `json:"answerCount"`
	DurationSeconds  int             `json:"durationSeconds"`
	LiveAt           *time.Time      `json:"liveAt,omitempty"`
	CreatedAt        time.Time       `json:"createdAt"`
	EndedAt          *time.Time      `json:"endedAt,omitempty"`
}

func toInterviewDTO(in domain.Interview) InterviewDTO {
	var transcript json.RawMessage
	if len(in.Transcript) > 0 {
		transcript = json.RawMessage(in.Transcript)
	}
	var scores json.RawMessage
	if len(in.EvaluationScores) > 0 {
		scores = json.RawMessage(in.EvaluationScores)
	}
	return InterviewDTO{
		ID:               in.ID,
		ResumeID:         in.ResumeID,
		LiveKitRoomName:  in.LiveKitRoomName,
		Status:           string(in.Status),
		Transcript:       transcript,
		EvaluationScores: scores,
		AnswerCount:      in.AnswerCount,
		DurationSeconds:  in.DurationSeconds,
		LiveAt:           in.LiveAt,
		CreatedAt:        in.CreatedAt,
		EndedAt:          in.EndedAt,
	}
}

type warmupResponse struct {
	Body struct {
		OK bool `json:"ok"`
	}
}

type startInterviewInput struct {
	IdempotencyKey string `header:"Idempotency-Key" required:"true" minLength:"1" doc:"Idempotency key"`
	Body           struct {
		ResumeID      string `json:"resumeId" doc:"Resume ID"`
		Style         string `json:"style,omitempty" doc:"Interview style"`
		QuestionCount int    `json:"questionCount,omitempty" minimum:"1" maximum:"10" doc:"Number of questions"`
	}
}

type startInterviewResponse struct {
	Body struct {
		InterviewID string `json:"interviewId"`
		RoomToken   string `json:"roomToken"`
		WSURL       string `json:"wsUrl"`
	}
}

type getInterviewInput struct {
	ID string `path:"id" doc:"Interview ID"`
}

type interviewResponse struct {
	Body struct {
		Interview InterviewDTO `json:"interview"`
	}
}

func registerInterviewRoutes(api huma.API, deps Dependencies) {
	huma.Register(api, huma.Operation{
		OperationID: "post-interviews-warmup",
		Method:      http.MethodPost,
		Path:        "/api/v1/interviews/warmup",
		Summary:     "Wake the voice worker before starting an interview",
		Tags:        []string{"Interviews"},
	}, func(ctx context.Context, _ *struct{}) (*warmupResponse, error) {
		if _, ok := userFromContext(ctx); !ok {
			return nil, MapDomainError(domain.ErrUnauthorized)
		}
		if deps.Interviews == nil {
			return nil, huma.NewError(http.StatusInternalServerError, "interview service unavailable")
		}
		if err := deps.Interviews.Warmup(ctx); err != nil {
			return nil, huma.NewError(http.StatusServiceUnavailable, "worker warming up")
		}
		resp := &warmupResponse{}
		resp.Body.OK = true
		return resp, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "post-interviews",
		Method:        http.MethodPost,
		Path:          "/api/v1/interviews",
		Summary:       "Start a new voice interview",
		DefaultStatus: http.StatusCreated,
		Tags:          []string{"Interviews"},
	}, func(ctx context.Context, input *startInterviewInput) (*startInterviewResponse, error) {
		user, ok := userFromContext(ctx)
		if !ok {
			return nil, MapDomainError(domain.ErrUnauthorized)
		}
		if err := enforceUserRateLimit(deps.RateLimiter, "interview", user.ID, 5, time.Minute); err != nil {
			return nil, err
		}
		if strings.TrimSpace(input.IdempotencyKey) == "" {
			return nil, huma.NewError(http.StatusBadRequest, "Idempotency-Key header is required")
		}
		if deps.Interviews == nil {
			return nil, huma.NewError(http.StatusInternalServerError, "interview service unavailable")
		}

		res, _, err := deps.Interviews.Start(
			ctx,
			user.ID,
			input.Body.ResumeID,
			input.Body.Style,
			input.Body.QuestionCount,
			input.IdempotencyKey,
			traceparentFromContext(ctx),
		)
		if err != nil {
			return nil, MapDomainError(err)
		}
		resp := &startInterviewResponse{}
		resp.Body.InterviewID = res.InterviewID
		resp.Body.RoomToken = res.RoomToken
		resp.Body.WSURL = res.WSURL
		return resp, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get-interview",
		Method:      http.MethodGet,
		Path:        "/api/v1/interviews/{id}",
		Summary:     "Get interview status, transcript, and evaluation scores",
		Tags:        []string{"Interviews"},
	}, func(ctx context.Context, input *getInterviewInput) (*interviewResponse, error) {
		user, ok := userFromContext(ctx)
		if !ok {
			return nil, MapDomainError(domain.ErrUnauthorized)
		}
		if deps.Interviews == nil {
			return nil, huma.NewError(http.StatusInternalServerError, "interview service unavailable")
		}
		interview, err := deps.Interviews.Get(ctx, input.ID, user.ID)
		if err != nil {
			return nil, MapDomainError(err)
		}
		resp := &interviewResponse{}
		resp.Body.Interview = toInterviewDTO(interview)
		return resp, nil
	})
}

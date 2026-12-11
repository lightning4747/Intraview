package http

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/bow/intraview/apps/api/internal/domain"
)

type internalInterviewIDInput struct {
	ID string `path:"id" doc:"Interview ID"`
}

type internalHeartbeatInput struct {
	ID   string `path:"id" doc:"Interview ID"`
	Body struct {
		Transcript      []domain.TranscriptTurn `json:"transcript"`
		AnswerCount     int                     `json:"answerCount" minimum:"0"`
		DurationSeconds int                     `json:"durationSeconds" minimum:"0"`
	}
}

type internalOKResponse struct {
	Body struct {
		OK    bool `json:"ok"`
		Moved bool `json:"moved,omitempty"`
	}
}

func registerInternalRoutes(api huma.API, deps Dependencies) {
	huma.Register(api, huma.Operation{
		OperationID: "internal-interview-started",
		Method:      http.MethodPost,
		Path:        "/internal/interviews/{id}/started",
		Summary:     "Worker callback marking interview as LIVE",
		Hidden:      true,
		Tags:        []string{"Internal"},
	}, func(ctx context.Context, input *internalInterviewIDInput) (*internalOKResponse, error) {
		if deps.Interviews == nil {
			return nil, huma.NewError(http.StatusInternalServerError, "interview service unavailable")
		}
		moved, err := deps.Interviews.MarkStarted(ctx, input.ID)
		if err != nil {
			return nil, MapDomainError(err)
		}
		resp := &internalOKResponse{}
		resp.Body.OK = true
		resp.Body.Moved = moved
		return resp, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "internal-interview-heartbeat",
		Method:      http.MethodPost,
		Path:        "/internal/interviews/{id}/heartbeat",
		Summary:     "Worker callback persisting incremental transcript and answer count",
		Hidden:      true,
		Tags:        []string{"Internal"},
	}, func(ctx context.Context, input *internalHeartbeatInput) (*internalOKResponse, error) {
		if deps.Interviews == nil {
			return nil, huma.NewError(http.StatusInternalServerError, "interview service unavailable")
		}
		transcriptBytes, err := json.Marshal(input.Body.Transcript)
		if err != nil {
			return nil, huma.NewError(http.StatusBadRequest, "invalid transcript")
		}
		if err := deps.Interviews.Heartbeat(ctx, input.ID, transcriptBytes, input.Body.AnswerCount, input.Body.DurationSeconds); err != nil {
			return nil, MapDomainError(err)
		}
		resp := &internalOKResponse{}
		resp.Body.OK = true
		return resp, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "internal-interview-complete",
		Method:      http.MethodPost,
		Path:        "/internal/interviews/{id}/complete",
		Summary:     "Worker callback finalizing an interview",
		Hidden:      true,
		Tags:        []string{"Internal"},
	}, func(ctx context.Context, input *internalHeartbeatInput) (*internalOKResponse, error) {
		if deps.Interviews == nil {
			return nil, huma.NewError(http.StatusInternalServerError, "interview service unavailable")
		}
		transcriptBytes, err := json.Marshal(input.Body.Transcript)
		if err != nil {
			return nil, huma.NewError(http.StatusBadRequest, "invalid transcript")
		}
		if err := deps.Interviews.CompleteFromWorker(
			ctx,
			input.ID,
			transcriptBytes,
			input.Body.AnswerCount,
			input.Body.DurationSeconds,
			traceparentFromContext(ctx),
		); err != nil {
			return nil, MapDomainError(err)
		}
		resp := &internalOKResponse{}
		resp.Body.OK = true
		return resp, nil
	})
}

package application

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/google/uuid"

	"github.com/bow/intraview/apps/api/internal/domain"
)

type JobService struct {
	store domain.Store
	cfg   Config
}

func NewJobService(store domain.Store, cfg Config) *JobService {
	return &JobService{store: store, cfg: cfg}
}

type EnqueueJobResponse struct {
	JobID string `json:"jobId"`
}

func (s *JobService) Enqueue(
	ctx context.Context,
	userID string,
	resumeID string,
	action domain.ActionType,
	spiceLevel string,
	idempotencyKey string,
	traceparent string,
) (EnqueueJobResponse, bool, error) {
	if s.cfg.KillSwitches.DisableLLMJobs {
		return EnqueueJobResponse{}, false, domain.ErrKillSwitchActive
	}
	if action != domain.ActionRoast && action != domain.ActionImprove {
		return EnqueueJobResponse{}, false, fmt.Errorf("%w: unsupported job action %q", domain.ErrValidation, action)
	}
	if action == domain.ActionRoast {
		if spiceLevel == "" {
			spiceLevel = "medium"
		}
		switch spiceLevel {
		case "mild", "medium", "extra":
		default:
			return EnqueueJobResponse{}, false, fmt.Errorf("%w: invalid spiceLevel %q", domain.ErrValidation, spiceLevel)
		}
	}

	// Ensure the resume belongs to this user and hasn't expired.
	if _, err := s.store.GetResumeByID(ctx, resumeID, userID); err != nil {
		return EnqueueJobResponse{}, false, err
	}

	cost, err := domain.CreditCost(action)
	if err != nil {
		return EnqueueJobResponse{}, false, err
	}
	dailyCap := s.cfg.DailyCaps.Roasts
	if action == domain.ActionImprove {
		dailyCap = s.cfg.DailyCaps.Improves
	}

	jobID := uuid.NewString()
	reqHash := HashRequest(string(action), resumeID, spiceLevel)
	outcome, err := runIdempotentDebitTx(
		ctx,
		s.store,
		userID,
		idempotencyKey,
		reqHash,
		string(action),
		dailyCap,
		cost,
		jobID,
		fmt.Sprintf("%s job %s", action, jobID),
		func(tx domain.Tx) (int, any, error) {
			riverJobID, err := tx.EnqueueRoastOrImprove(ctx, jobID, userID, resumeID, action, spiceLevel, traceparent)
			if err != nil {
				return 0, nil, err
			}
			if _, err := tx.CreateJob(ctx, domain.Job{
				ID:         jobID,
				UserID:     userID,
				ResumeID:   resumeID,
				RiverJobID: &riverJobID,
				ActionType: action,
				Status:     domain.JobStatusPending,
			}); err != nil {
				return 0, nil, err
			}
			return http.StatusAccepted, EnqueueJobResponse{JobID: jobID}, nil
		},
	)
	if err != nil {
		return EnqueueJobResponse{}, false, err
	}

	var resp EnqueueJobResponse
	if err := json.Unmarshal(outcome.Body, &resp); err != nil {
		return EnqueueJobResponse{}, false, err
	}
	return resp, outcome.Replayed, nil
}

func (s *JobService) Get(ctx context.Context, jobID, userID string) (domain.Job, error) {
	return s.store.GetJobByID(ctx, jobID, userID)
}

package application

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/bow/intraview/apps/api/internal/domain"
)

type InterviewService struct {
	store   domain.Store
	lk      domain.LiveKitClient
	worker  domain.WorkerControlClient
	llm     domain.LLMProvider
	cfg     Config
}

func NewInterviewService(
	store domain.Store,
	lk domain.LiveKitClient,
	worker domain.WorkerControlClient,
	llm domain.LLMProvider,
	cfg Config,
) *InterviewService {
	return &InterviewService{
		store:  store,
		lk:     lk,
		worker: worker,
		llm:    llm,
		cfg:    cfg,
	}
}

type StartInterviewResponse struct {
	InterviewID string `json:"interviewId"`
	RoomToken   string `json:"roomToken"`
	WSURL       string `json:"wsUrl"`
}

func (s *InterviewService) Warmup(ctx context.Context) error {
	return s.worker.Healthz(ctx)
}

func (s *InterviewService) Start(
	ctx context.Context,
	userID string,
	resumeID string,
	style string,
	questionCount int,
	idempotencyKey string,
	traceparent string,
) (StartInterviewResponse, bool, error) {
	if s.cfg.KillSwitches.DisableInterviews {
		return StartInterviewResponse{}, false, domain.ErrKillSwitchActive
	}
	if style == "" {
		style = "balanced"
	}
	if questionCount <= 0 || questionCount > 10 {
		questionCount = 5
	}

	resume, err := s.store.GetResumeByID(ctx, resumeID, userID)
	if err != nil {
		return StartInterviewResponse{}, false, err
	}

	cost, err := domain.CreditCost(domain.ActionInterview)
	if err != nil {
		return StartInterviewResponse{}, false, err
	}

	interviewID := uuid.NewString()
	roomName := "intraview-" + interviewID
	reqHash := HashRequest("interview", resumeID, style, fmt.Sprintf("%d", questionCount))

	// Mint token and generate questions before committing the debit if possible, or
	// generate questions inside the flow? Generating questions can take 1-3s; doing it
	// before the TX avoids holding DB locks while waiting on LLM, and if LLM fails
	// the user is not debited.
	questions, err := s.llm.GenerateInterviewQuestions(ctx, resume.ExtractedText, style, questionCount)
	if err != nil {
		return StartInterviewResponse{}, false, err
	}

	roomToken, err := s.lk.MintParticipantToken(ctx, roomName, "candidate-"+userID, "Candidate", 20*time.Minute)
	if err != nil {
		return StartInterviewResponse{}, false, err
	}

	if err := s.lk.CreateRoom(ctx, roomName, 2, 30); err != nil {
		return StartInterviewResponse{}, false, err
	}

	outcome, err := runIdempotentDebitTx(
		ctx,
		s.store,
		userID,
		idempotencyKey,
		reqHash,
		string(domain.ActionInterview),
		s.cfg.DailyCaps.Interviews,
		cost,
		interviewID,
		fmt.Sprintf("voice interview %s", interviewID),
		func(tx domain.Tx) (int, any, error) {
			if _, err := tx.CreateInterview(ctx, domain.Interview{
				ID:              interviewID,
				UserID:          userID,
				ResumeID:        resumeID,
				LiveKitRoomName: roomName,
				Status:          domain.InterviewCreated,
			}); err != nil {
				return 0, nil, err
			}
			if err := tx.EnqueueInterviewWatchdog(ctx, interviewID, s.cfg.InterviewWatchdog, traceparent); err != nil {
				return 0, nil, err
			}
			if err := tx.EnqueueInterviewReaper(ctx, interviewID, s.cfg.InterviewReaper, traceparent); err != nil {
				return 0, nil, err
			}
			return http.StatusCreated, StartInterviewResponse{
				InterviewID: interviewID,
				RoomToken:   roomToken,
				WSURL:       s.lk.WSURL(),
			}, nil
		},
	)
	if err != nil {
		return StartInterviewResponse{}, false, err
	}

	var resp StartInterviewResponse
	if err := json.Unmarshal(outcome.Body, &resp); err != nil {
		return StartInterviewResponse{}, false, err
	}
	if outcome.Replayed {
		return resp, true, nil
	}

	plan := domain.InterviewPlan{
		InterviewID: interviewID,
		Identity:    "candidate-" + userID,
		Questions:   questions,
		MaxMinutes:  10,
	}
	meta, _ := json.Marshal(plan)

	// Dispatch agent and notify worker; if dispatch fails, the 90s watchdog
	// will cleanly transition WAITING_FOR_WORKER/CREATED -> FAILED_NO_WORKER -> REFUNDED.
	_ = s.lk.DispatchAgent(ctx, roomName, meta)
	_ = s.worker.JoinInterview(ctx, interviewID, roomName, plan)
	_, _, _ = s.store.TransitionInterviewStatus(ctx, interviewID, domain.InterviewCreated, domain.InterviewWaitingForWorker)

	return resp, false, nil
}

func (s *InterviewService) MarkStarted(ctx context.Context, interviewID string) (bool, error) {
	_, moved, err := s.store.MarkInterviewLive(ctx, interviewID)
	return moved, err
}

func (s *InterviewService) Heartbeat(ctx context.Context, interviewID string, transcript []byte, answerCount, durationSeconds int) error {
	return s.store.UpdateInterviewHeartbeat(ctx, interviewID, transcript, answerCount, durationSeconds)
}

func (s *InterviewService) CompleteFromWorker(
	ctx context.Context,
	interviewID string,
	transcript []byte,
	answerCount int,
	durationSeconds int,
	traceparent string,
) error {
	return s.store.WithinTx(ctx, func(tx domain.Tx) error {
		_, moved, err := tx.CompleteInterviewToFinalizing(ctx, interviewID, transcript, answerCount, durationSeconds)
		if err != nil || !moved {
			return err
		}
		return tx.EnqueueFinalizeInterview(ctx, interviewID, traceparent)
	})
}

func (s *InterviewService) HandleLiveKitWebhook(ctx context.Context, roomName string, traceparent string) error {
	interview, err := s.store.GetInterviewByRoomName(ctx, roomName)
	if err != nil {
		return err
	}
	if interview.Status != domain.InterviewLive {
		return nil
	}
	return s.store.WithinTx(ctx, func(tx domain.Tx) error {
		_, moved, err := tx.MoveLiveToFinalizing(ctx, interview.ID)
		if err != nil || !moved {
			return err
		}
		return tx.EnqueueFinalizeInterview(ctx, interview.ID, traceparent)
	})
}

func (s *InterviewService) Get(ctx context.Context, interviewID, userID string) (domain.Interview, error) {
	return s.store.GetInterviewByID(ctx, interviewID, userID)
}

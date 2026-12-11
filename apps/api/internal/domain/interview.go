package domain

import (
	"fmt"
	"time"
)

type InterviewStatus string

const (
	InterviewCreated            InterviewStatus = "CREATED"
	InterviewWaitingForWorker   InterviewStatus = "WAITING_FOR_WORKER"
	InterviewLive               InterviewStatus = "LIVE"
	InterviewFailedNoWorker     InterviewStatus = "FAILED_NO_WORKER"
	InterviewFinalizing         InterviewStatus = "FINALIZING"
	InterviewCompleted          InterviewStatus = "COMPLETED"
	InterviewAbandonedDisconn   InterviewStatus = "ABANDONED_DISCONNECT"
	InterviewRefunded           InterviewStatus = "REFUNDED"
)

var validInterviewTransitions = map[InterviewStatus]map[InterviewStatus]bool{
	InterviewCreated: {
		InterviewWaitingForWorker: true,
		InterviewFailedNoWorker:   true,
	},
	InterviewWaitingForWorker: {
		InterviewLive:           true,
		InterviewFailedNoWorker: true,
	},
	InterviewLive: {
		InterviewFinalizing: true,
	},
	InterviewFailedNoWorker: {
		InterviewRefunded: true,
	},
	InterviewFinalizing: {
		InterviewCompleted:        true,
		InterviewAbandonedDisconn: true,
	},
	InterviewAbandonedDisconn: {
		InterviewRefunded: true,
	},
	InterviewCompleted: {},
	InterviewRefunded:  {},
}

func CanTransitionInterview(from, to InterviewStatus) bool {
	targets, ok := validInterviewTransitions[from]
	if !ok {
		return false
	}
	return targets[to]
}

func (s InterviewStatus) IsTerminal() bool {
	return s == InterviewCompleted || s == InterviewRefunded
}

func EvaluateInterviewOutcome(answerCount int) InterviewStatus {
	if answerCount >= 1 {
		return InterviewCompleted
	}
	return InterviewAbandonedDisconn
}

type TranscriptTurn struct {
	QuestionIndex int    `json:"questionIndex"`
	Question      string `json:"question"`
	Answer        string `json:"answer"`
}

type InterviewEvaluation struct {
	OverallScore  int                  `json:"overallScore"`
	Summary       string               `json:"summary"`
	Strengths     []string             `json:"strengths"`
	Improvements  []string             `json:"improvements"`
	QuestionNotes []InterviewScoreNote `json:"questionNotes"`
}

type InterviewScoreNote struct {
	QuestionIndex int    `json:"questionIndex"`
	Score         int    `json:"score"`
	Feedback      string `json:"feedback"`
}

func ValidateInterviewEvaluation(e *InterviewEvaluation) error {
	if e == nil || e.Summary == "" {
		return fmt.Errorf("%w: evaluation missing summary", ErrValidation)
	}
	e.OverallScore = ClampScore(e.OverallScore, 1, 10)
	for i := range e.QuestionNotes {
		e.QuestionNotes[i].Score = ClampScore(e.QuestionNotes[i].Score, 1, 10)
	}
	return nil
}

type Interview struct {
	ID               string
	UserID           string
	ResumeID         string
	LiveKitRoomName  string
	Status           InterviewStatus
	Transcript       []byte
	EvaluationScores []byte
	AnswerCount      int
	DurationSeconds  int
	LiveAt           *time.Time
	CreatedAt        time.Time
	EndedAt          *time.Time
}

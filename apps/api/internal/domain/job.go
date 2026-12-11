package domain

import (
	"fmt"
	"time"
)

type JobStatus string

const (
	JobStatusPending    JobStatus = "PENDING"
	JobStatusProcessing JobStatus = "PROCESSING"
	JobStatusCompleted  JobStatus = "COMPLETED"
	JobStatusFailed     JobStatus = "FAILED"
)

var validJobTransitions = map[JobStatus]map[JobStatus]bool{
	JobStatusPending: {
		JobStatusProcessing: true,
		JobStatusCompleted:  true, // cache hit fast-path
		JobStatusFailed:     true,
	},
	JobStatusProcessing: {
		JobStatusProcessing: true, // River retry re-entering processing
		JobStatusCompleted:  true,
		JobStatusFailed:     true,
	},
	JobStatusCompleted: {},
	JobStatusFailed:    {},
}

func CanTransitionJob(from, to JobStatus) bool {
	targets, ok := validJobTransitions[from]
	if !ok {
		return false
	}
	return targets[to]
}

func (s JobStatus) IsTerminal() bool {
	return s == JobStatusCompleted || s == JobStatusFailed
}

type Job struct {
	ID            string
	UserID        string
	ResumeID      string
	RiverJobID    *int64
	ActionType    ActionType
	Status        JobStatus
	ModelUsed     string
	ResultPayload []byte
	ErrorMessage  string
	CreatedAt     time.Time
	CompletedAt   *time.Time
}

type RoastResult struct {
	SpiceLevel  string       `json:"spiceLevel"`
	Verdict     string       `json:"verdict"`
	BurnScore   int          `json:"burnScore"`
	Roasts      []RoastPoint `json:"roasts"`
	ClosingNote string       `json:"closingNote"`
}

type RoastPoint struct {
	Section string `json:"section"`
	Quote   string `json:"quote"`
	Critique string `json:"critique"`
}

type ImproveResult struct {
	Summary     string              `json:"summary"`
	Suggestions []ImproveSuggestion `json:"suggestions"`
}

type ImproveSuggestion struct {
	Section string `json:"section"`
	Reason  string `json:"reason"`
	Before  string `json:"before"`
	After   string `json:"after"`
}

func ClampScore(v, minVal, maxVal int) int {
	if v < minVal {
		return minVal
	}
	if v > maxVal {
		return maxVal
	}
	return v
}

func ValidateRoastResult(r *RoastResult) error {
	if r == nil || r.Verdict == "" || len(r.Roasts) == 0 {
		return fmt.Errorf("%w: roast result missing verdict or roasts", ErrValidation)
	}
	r.BurnScore = ClampScore(r.BurnScore, 1, 10)
	return nil
}

func ValidateImproveResult(r *ImproveResult) error {
	if r == nil || r.Summary == "" || len(r.Suggestions) == 0 {
		return fmt.Errorf("%w: improve result missing summary or suggestions", ErrValidation)
	}
	for _, s := range r.Suggestions {
		if s.Before == "" || s.After == "" {
			return fmt.Errorf("%w: improve suggestion missing before/after", ErrValidation)
		}
	}
	return nil
}

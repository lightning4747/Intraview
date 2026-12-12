package queue

import "github.com/riverqueue/river"

// RoastImproveArgs enqueues an async resume roast or improve LLM job.
type RoastImproveArgs struct {
	JobID       string `json:"job_id"`
	UserID      string `json:"user_id"`
	ResumeID    string `json:"resume_id"`
	Action      string `json:"action"`
	Traceparent string `json:"traceparent,omitempty"`
}

func (RoastImproveArgs) Kind() string { return "roast_improve" }

func (RoastImproveArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{MaxAttempts: 3}
}

// InterviewWatchdogArgs checks whether a newly created interview reached LIVE within 90s.
type InterviewWatchdogArgs struct {
	InterviewID string `json:"interview_id"`
	Traceparent string `json:"traceparent,omitempty"`
}

func (InterviewWatchdogArgs) Kind() string { return "interview_watchdog" }

func (InterviewWatchdogArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{MaxAttempts: 3}
}

// InterviewReaperArgs ensures a LIVE interview cannot remain stranded past max duration + grace.
type InterviewReaperArgs struct {
	InterviewID string `json:"interview_id"`
	Traceparent string `json:"traceparent,omitempty"`
}

func (InterviewReaperArgs) Kind() string { return "interview_reaper" }

func (InterviewReaperArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{MaxAttempts: 3}
}

// FinalizeInterviewArgs scores a completed interview or refunds a zero-answer disconnect.
type FinalizeInterviewArgs struct {
	InterviewID string `json:"interview_id"`
	Traceparent string `json:"traceparent,omitempty"`
}

func (FinalizeInterviewArgs) Kind() string { return "finalize_interview" }

func (FinalizeInterviewArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{MaxAttempts: 3}
}

// CleanupSessionsArgs purges expired sessions.
type CleanupSessionsArgs struct{}

func (CleanupSessionsArgs) Kind() string { return "cleanup_sessions" }

// CleanupIdempotencyArgs purges idempotency keys older than 24h.
type CleanupIdempotencyArgs struct{}

func (CleanupIdempotencyArgs) Kind() string { return "cleanup_idempotency" }

// CleanupResumesArgs purges expired resumes (7-day retention).
type CleanupResumesArgs struct{}

func (CleanupResumesArgs) Kind() string { return "cleanup_resumes" }

// CleanupLLMCacheArgs purges expired llm_cache entries.
type CleanupLLMCacheArgs struct{}

func (CleanupLLMCacheArgs) Kind() string { return "cleanup_llm_cache" }

// CleanupDeletedUsersArgs permanently hard-deletes soft-deleted users past the 30-day retention period.
type CleanupDeletedUsersArgs struct{}

func (CleanupDeletedUsersArgs) Kind() string { return "cleanup_deleted_users" }

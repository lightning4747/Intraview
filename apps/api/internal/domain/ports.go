package domain

import (
	"context"
	"time"
)

type User struct {
	ID            string
	Email         string
	PasswordHash  string
	CreditBalance int
	CreatedAt     time.Time
	DeletedAt     *time.Time
}

type Session struct {
	TokenHash  []byte
	UserID     string
	ExpiresAt  time.Time
	LastSeenAt time.Time
}

type Resume struct {
	ID            string
	UserID        string
	Title         string
	ExtractedText string
	ContentSHA256 string
	CreatedAt     time.Time
	ExpiresAt     time.Time
	LatestRoast   []byte
	LatestImprove []byte
}

type IdempotencyRecord struct {
	UserID         string
	Key            string
	RequestHash    string
	ResponseStatus *int
	ResponseBody   []byte
	CreatedAt      time.Time
}

type Tx interface {
	CreateUser(ctx context.Context, user User) (User, error)
	GetUserByEmailIncludingDeletedForUpdate(ctx context.Context, email string) (User, error)
	RestoreSoftDeletedUser(ctx context.Context, userID, passwordHash string) (User, error)
	DeleteUser(ctx context.Context, userID string) error
	HardDeleteUser(ctx context.Context, userID string) error
	DebitUserCredits(ctx context.Context, userID string, cost int) (int, error)
	CreditUserBalance(ctx context.Context, userID string, amount int) (int, error)
	InsertCreditLedger(ctx context.Context, id string, userID *string, delta int, kind LedgerKind, referenceID string, note string) (bool, error)
	IncrementDailyUsageIfUnderCap(ctx context.Context, resource string, cap int) (int, error)

	TryInsertIdempotencyKey(ctx context.Context, userID, key, requestHash string) (inserted bool, existing IdempotencyRecord, err error)
	CompleteIdempotencyKey(ctx context.Context, userID, key string, status int, body []byte) error

	CreateJob(ctx context.Context, job Job) (Job, error)
	FailJob(ctx context.Context, jobID, errMsg string) (bool, error)

	CreateInterview(ctx context.Context, interview Interview) (Interview, error)
	TransitionInterviewStatus(ctx context.Context, interviewID string, from, to InterviewStatus) (Interview, bool, error)
	ExpireUnstartedInterview(ctx context.Context, interviewID string) (Interview, bool, error)
	CompleteInterviewToFinalizing(ctx context.Context, interviewID string, transcript []byte, answerCount, durationSeconds int) (Interview, bool, error)
	MoveLiveToFinalizing(ctx context.Context, interviewID string) (Interview, bool, error)
	FinalizeInterviewCompleted(ctx context.Context, interviewID string, scores []byte) (Interview, bool, error)
	FinalizeInterviewAbandoned(ctx context.Context, interviewID string) (Interview, bool, error)

	EnqueueRoastOrImprove(ctx context.Context, jobID, userID, resumeID string, action ActionType, traceparent string) (int64, error)
	EnqueueInterviewWatchdog(ctx context.Context, interviewID string, delay time.Duration, traceparent string) error
	EnqueueInterviewReaper(ctx context.Context, interviewID string, delay time.Duration, traceparent string) error
	EnqueueFinalizeInterview(ctx context.Context, interviewID string, traceparent string) error
}

type Store interface {
	WithinTx(ctx context.Context, fn func(tx Tx) error) error

	GetUserByEmail(ctx context.Context, email string) (User, error)
	GetUserByID(ctx context.Context, userID string) (User, error)
	DeleteUser(ctx context.Context, userID string) error
	GetDailyUsage(ctx context.Context, resource string) (int, error)
	GetIdempotencyKey(ctx context.Context, userID, key string) (IdempotencyRecord, error)

	CreateSession(ctx context.Context, s Session) error
	GetSessionWithUser(ctx context.Context, tokenHash []byte) (Session, User, error)
	TouchSession(ctx context.Context, tokenHash []byte, expiresAt, lastSeenAt time.Time) error
	DeleteSession(ctx context.Context, tokenHash []byte) error

	CreateResume(ctx context.Context, r Resume) (Resume, error)
	GetResumeByID(ctx context.Context, resumeID, userID string) (Resume, error)
	ListResumesByUser(ctx context.Context, userID string) ([]Resume, error)

	GetJobByID(ctx context.Context, jobID, userID string) (Job, error)

	GetInterviewByID(ctx context.Context, interviewID, userID string) (Interview, error)
	GetInterviewByRoomName(ctx context.Context, roomName string) (Interview, error)
	TransitionInterviewStatus(ctx context.Context, interviewID string, from, to InterviewStatus) (Interview, bool, error)
	MarkInterviewLive(ctx context.Context, interviewID string) (Interview, bool, error)
	UpdateInterviewHeartbeat(ctx context.Context, interviewID string, transcript []byte, answerCount, durationSeconds int) error
	CompleteInterviewToFinalizing(ctx context.Context, interviewID string, transcript []byte, answerCount, durationSeconds int) (Interview, bool, error)
	MoveLiveToFinalizing(ctx context.Context, interviewID string) (Interview, bool, error)
}

type PasswordHasher interface {
	Hash(ctx context.Context, password string) (string, error)
	Verify(ctx context.Context, password, encodedHash string) (bool, error)
}

type TurnstileVerifier interface {
	Verify(ctx context.Context, token, remoteIP string) error
}

type DocParser interface {
	Healthz(ctx context.Context) error
	ParseResume(ctx context.Context, filename string, data []byte) (string, error)
}

type LiveKitQuestion struct {
	Index int    `json:"index"`
	Topic string `json:"topic"`
	Text  string `json:"text"`
}

type InterviewPlan struct {
	InterviewID string            `json:"interviewId"`
	Identity    string            `json:"identity"`
	Questions   []LiveKitQuestion `json:"questions"`
	MaxMinutes  int               `json:"maxMinutes"`
}

type LiveKitWebhookEvent struct {
	Event    string
	RoomName string
}

type LiveKitClient interface {
	CreateRoom(ctx context.Context, roomName string, maxParticipants, emptyTimeoutSeconds int) error
	MintParticipantToken(ctx context.Context, roomName, identity, name string, ttl time.Duration) (string, error)
	DispatchAgent(ctx context.Context, roomName string, metadata []byte) error
	WSURL() string
}

type WorkerControlClient interface {
	Healthz(ctx context.Context) error
	JoinInterview(ctx context.Context, interviewID, roomName string, plan InterviewPlan) error
}

type LLMProvider interface {
	RoastResume(ctx context.Context, resumeText string) (RoastResult, string, error)
	ImproveResume(ctx context.Context, resumeText string) (ImproveResult, string, error)
	GenerateInterviewQuestions(ctx context.Context, resumeText, style string, count int) ([]LiveKitQuestion, error)
	ScoreInterview(ctx context.Context, resumeText string, turns []TranscriptTurn) (InterviewEvaluation, error)
}

type RateLimiter interface {
	Allow(key string, limit int, window time.Duration) bool
}

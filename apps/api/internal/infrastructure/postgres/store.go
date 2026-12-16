package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/bow/intraview/apps/api/internal/domain"
	"github.com/bow/intraview/apps/api/internal/infrastructure/postgres/gen"
	"github.com/bow/intraview/apps/api/internal/infrastructure/queue"
)

// NewPool creates a pgxpool.Pool sized for Neon free tier (MaxConns 8) with
// health checks and cold-start ping retries.
func NewPool(ctx context.Context, databaseURL string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, fmt.Errorf("parse database url: %w", err)
	}
	cfg.MaxConns = 8
	cfg.MinConns = 1
	cfg.MaxConnLifetime = 30 * time.Minute
	cfg.MaxConnIdleTime = 5 * time.Minute
	cfg.HealthCheckPeriod = 30 * time.Second

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("create pgx pool: %w", err)
	}

	backoff := 500 * time.Millisecond
	var lastErr error
	for attempt := 0; attempt < 5; attempt++ {
		pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		lastErr = pool.Ping(pingCtx)
		cancel()
		if lastErr == nil {
			return pool, nil
		}
		if attempt == 4 {
			break
		}
		select {
		case <-ctx.Done():
			pool.Close()
			return nil, ctx.Err()
		case <-time.After(backoff):
		}
		backoff *= 2
	}

	pool.Close()
	return nil, fmt.Errorf("database ping failed after retries: %w", lastErr)
}

// Store implements domain.Store backed by PostgreSQL, sqlc, and River.
type Store struct {
	pool        *pgxpool.Pool
	q           *gen.Queries
	riverClient *river.Client[pgx.Tx]
}

// NewStore constructs a Store. Call SetRiverClient once the River client is initialized.
func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{
		pool: pool,
		q:    gen.New(pool),
	}
}

// SetRiverClient wires the River client used for transactional job insertion.
func (s *Store) SetRiverClient(rc *river.Client[pgx.Tx]) {
	s.riverClient = rc
}

// Queries returns the underlying sqlc Queries handle for infrastructure workers.
func (s *Store) Queries() *gen.Queries {
	return s.q
}

// Ping verifies database connectivity.
func (s *Store) Ping(ctx context.Context) error {
	return s.pool.Ping(ctx)
}

// WithinTx executes fn inside a single PostgreSQL transaction.
func (s *Store) WithinTx(ctx context.Context, fn func(tx domain.Tx) error) error {
	pgTx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() {
		_ = pgTx.Rollback(ctx)
	}()

	wrapped := &pgxTx{
		tx:          pgTx,
		q:           s.q.WithTx(pgTx),
		riverClient: s.riverClient,
	}
	if err := fn(wrapped); err != nil {
		return err
	}
	return pgTx.Commit(ctx)
}

func (s *Store) GetUserByEmail(ctx context.Context, email string) (domain.User, error) {
	u, err := s.q.GetUserByEmail(ctx, email)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.User{}, domain.ErrNotFound
		}
		return domain.User{}, err
	}
	return mapUser(u), nil
}

func (s *Store) GetUserByID(ctx context.Context, userID string) (domain.User, error) {
	id, err := parseUUID(userID)
	if err != nil {
		return domain.User{}, err
	}
	u, err := s.q.GetUserByID(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.User{}, domain.ErrNotFound
		}
		return domain.User{}, err
	}
	return mapUser(u), nil
}

func (s *Store) DeleteUser(ctx context.Context, userID string) error {
	return s.WithinTx(ctx, func(tx domain.Tx) error {
		return tx.DeleteUser(ctx, userID)
	})
}

func (s *Store) GetDailyUsage(ctx context.Context, resource string) (int, error) {
	count, err := s.q.GetDailyUsage(ctx, resource)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, nil
		}
		return 0, err
	}
	return int(count), nil
}

func (s *Store) GetIdempotencyKey(ctx context.Context, userID, key string) (domain.IdempotencyRecord, error) {
	uid, err := parseUUID(userID)
	if err != nil {
		return domain.IdempotencyRecord{}, err
	}
	row, err := s.q.GetIdempotencyKey(ctx, gen.GetIdempotencyKeyParams{
		UserID: uid,
		Key:    key,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.IdempotencyRecord{}, domain.ErrNotFound
		}
		return domain.IdempotencyRecord{}, err
	}
	return mapIdempotency(row), nil
}

func (s *Store) CreateSession(ctx context.Context, sess domain.Session) error {
	uid, err := parseUUID(sess.UserID)
	if err != nil {
		return err
	}
	_, err = s.q.CreateSession(ctx, gen.CreateSessionParams{
		TokenHash:  sess.TokenHash,
		UserID:     uid,
		ExpiresAt:  sess.ExpiresAt,
		LastSeenAt: sess.LastSeenAt,
	})
	return err
}

func (s *Store) GetSessionWithUser(ctx context.Context, tokenHash []byte) (domain.Session, domain.User, error) {
	row, err := s.q.GetSessionWithUser(ctx, tokenHash)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Session{}, domain.User{}, domain.ErrUnauthorized
		}
		return domain.Session{}, domain.User{}, err
	}
	sess := domain.Session{
		TokenHash:  row.TokenHash,
		UserID:     row.UserID.String(),
		ExpiresAt:  row.ExpiresAt,
		LastSeenAt: row.LastSeenAt,
	}
	user := domain.User{
		ID:            row.UserID.String(),
		Email:         row.Email,
		CreditBalance: int(row.CreditBalance),
		CreatedAt:     row.UserCreatedAt,
	}
	return sess, user, nil
}

func (s *Store) TouchSession(ctx context.Context, tokenHash []byte, expiresAt, lastSeenAt time.Time) error {
	return s.q.TouchSession(ctx, gen.TouchSessionParams{
		TokenHash:  tokenHash,
		ExpiresAt:  expiresAt,
		LastSeenAt: lastSeenAt,
	})
}

func (s *Store) DeleteSession(ctx context.Context, tokenHash []byte) error {
	return s.q.DeleteSession(ctx, tokenHash)
}

func (s *Store) CreateResume(ctx context.Context, r domain.Resume) (domain.Resume, error) {
	id, err := parseUUID(r.ID)
	if err != nil {
		return domain.Resume{}, err
	}
	uid, err := parseUUID(r.UserID)
	if err != nil {
		return domain.Resume{}, err
	}
	row, err := s.q.CreateResume(ctx, gen.CreateResumeParams{
		ID:            id,
		UserID:        uid,
		Title:         r.Title,
		ExtractedText: r.ExtractedText,
		ContentSha256: r.ContentSHA256,
		ExpiresAt:     r.ExpiresAt,
	})
	if err != nil {
		return domain.Resume{}, err
	}
	return mapResume(row), nil
}

func (s *Store) GetResumeByID(ctx context.Context, resumeID, userID string) (domain.Resume, error) {
	rid, err := parseUUID(resumeID)
	if err != nil {
		return domain.Resume{}, err
	}
	uid, err := parseUUID(userID)
	if err != nil {
		return domain.Resume{}, err
	}
	row, err := s.q.GetResumeByID(ctx, gen.GetResumeByIDParams{
		ID:     rid,
		UserID: uid,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Resume{}, domain.ErrNotFound
		}
		return domain.Resume{}, err
	}
	res := mapResume(row)
	jobRows, err := s.q.GetLatestCompletedJobsByResume(ctx, gen.GetLatestCompletedJobsByResumeParams{
		ResumeID: rid,
		UserID:   uid,
	})
	if err != nil {
		return domain.Resume{}, err
	}
	for _, j := range jobRows {
		switch domain.ActionType(j.ActionType) {
		case domain.ActionRoast:
			res.LatestRoast = j.ResultPayload
		case domain.ActionImprove:
			res.LatestImprove = j.ResultPayload
		}
	}
	return res, nil
}

func (s *Store) ListResumesByUser(ctx context.Context, userID string) ([]domain.Resume, error) {
	uid, err := parseUUID(userID)
	if err != nil {
		return nil, err
	}
	rows, err := s.q.ListResumesByUser(ctx, uid)
	if err != nil {
		return nil, err
	}
	out := make([]domain.Resume, 0, len(rows))
	for _, r := range rows {
		out = append(out, mapResume(r))
	}
	if len(out) == 0 {
		return out, nil
	}
	jobRows, err := s.q.ListLatestCompletedJobsByUser(ctx, uid)
	if err != nil {
		return nil, err
	}
	type latestPayloads struct {
		roast   []byte
		improve []byte
	}
	byResume := make(map[string]latestPayloads, len(out))
	for _, j := range jobRows {
		rid := j.ResumeID.String()
		p := byResume[rid]
		switch domain.ActionType(j.ActionType) {
		case domain.ActionRoast:
			p.roast = j.ResultPayload
		case domain.ActionImprove:
			p.improve = j.ResultPayload
		}
		byResume[rid] = p
	}
	for i := range out {
		if p, ok := byResume[out[i].ID]; ok {
			out[i].LatestRoast = p.roast
			out[i].LatestImprove = p.improve
		}
	}
	return out, nil
}

func (s *Store) GetJobByID(ctx context.Context, jobID, userID string) (domain.Job, error) {
	jid, err := parseUUID(jobID)
	if err != nil {
		return domain.Job{}, err
	}
	uid, err := parseUUID(userID)
	if err != nil {
		return domain.Job{}, err
	}
	row, err := s.q.GetJobByID(ctx, gen.GetJobByIDParams{
		ID:     jid,
		UserID: uid,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Job{}, domain.ErrNotFound
		}
		return domain.Job{}, err
	}
	return mapJob(row), nil
}

func (s *Store) GetInterviewByID(ctx context.Context, interviewID, userID string) (domain.Interview, error) {
	iid, err := parseUUID(interviewID)
	if err != nil {
		return domain.Interview{}, err
	}
	uid, err := parseUUID(userID)
	if err != nil {
		return domain.Interview{}, err
	}
	row, err := s.q.GetInterviewByID(ctx, gen.GetInterviewByIDParams{
		ID:     iid,
		UserID: uid,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Interview{}, domain.ErrNotFound
		}
		return domain.Interview{}, err
	}
	return mapInterview(row), nil
}

func (s *Store) GetInterviewByRoomName(ctx context.Context, roomName string) (domain.Interview, error) {
	row, err := s.q.GetInterviewByRoomName(ctx, roomName)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Interview{}, domain.ErrNotFound
		}
		return domain.Interview{}, err
	}
	return mapInterview(row), nil
}

func (s *Store) TransitionInterviewStatus(ctx context.Context, interviewID string, from, to domain.InterviewStatus) (domain.Interview, bool, error) {
	iid, err := parseUUID(interviewID)
	if err != nil {
		return domain.Interview{}, false, err
	}
	row, err := s.q.TransitionInterviewStatus(ctx, gen.TransitionInterviewStatusParams{
		ID:       iid,
		Status:   string(from),
		Status_2: string(to),
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Interview{}, false, nil
		}
		return domain.Interview{}, false, err
	}
	return mapInterview(row), true, nil
}

func (s *Store) MarkInterviewLive(ctx context.Context, interviewID string) (domain.Interview, bool, error) {
	iid, err := parseUUID(interviewID)
	if err != nil {
		return domain.Interview{}, false, err
	}
	row, err := s.q.MarkInterviewLive(ctx, iid)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Interview{}, false, nil
		}
		return domain.Interview{}, false, err
	}
	return mapInterview(row), true, nil
}

func (s *Store) UpdateInterviewHeartbeat(ctx context.Context, interviewID string, transcript []byte, answerCount, durationSeconds int) error {
	iid, err := parseUUID(interviewID)
	if err != nil {
		return err
	}
	_, err = s.q.UpdateInterviewHeartbeat(ctx, gen.UpdateInterviewHeartbeatParams{
		ID:              iid,
		Transcript:      transcript,
		AnswerCount:     int32(answerCount),
		DurationSeconds: int32(durationSeconds),
	})
	return err
}

func (s *Store) CompleteInterviewToFinalizing(ctx context.Context, interviewID string, transcript []byte, answerCount, durationSeconds int) (domain.Interview, bool, error) {
	iid, err := parseUUID(interviewID)
	if err != nil {
		return domain.Interview{}, false, err
	}
	row, err := s.q.CompleteInterviewToFinalizing(ctx, gen.CompleteInterviewToFinalizingParams{
		ID:              iid,
		Transcript:      transcript,
		AnswerCount:     int32(answerCount),
		DurationSeconds: int32(durationSeconds),
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Interview{}, false, nil
		}
		return domain.Interview{}, false, err
	}
	return mapInterview(row), true, nil
}

func (s *Store) MoveLiveToFinalizing(ctx context.Context, interviewID string) (domain.Interview, bool, error) {
	iid, err := parseUUID(interviewID)
	if err != nil {
		return domain.Interview{}, false, err
	}
	row, err := s.q.MoveLiveToFinalizing(ctx, iid)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Interview{}, false, nil
		}
		return domain.Interview{}, false, err
	}
	return mapInterview(row), true, nil
}

// pgxTx implements domain.Tx within an active pgx.Tx.
type pgxTx struct {
	tx          pgx.Tx
	q           *gen.Queries
	riverClient *river.Client[pgx.Tx]
}

func (t *pgxTx) CreateUser(ctx context.Context, user domain.User) (domain.User, error) {
	id, err := parseUUID(user.ID)
	if err != nil {
		return domain.User{}, err
	}
	row, err := t.q.CreateUser(ctx, gen.CreateUserParams{
		ID:            id,
		Email:         user.Email,
		PasswordHash:  user.PasswordHash,
		CreditBalance: int32(user.CreditBalance),
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return domain.User{}, domain.ErrEmailTaken
		}
		return domain.User{}, err
	}
	return mapUser(row), nil
}

func (t *pgxTx) GetUserByEmailIncludingDeletedForUpdate(ctx context.Context, email string) (domain.User, error) {
	u, err := t.q.GetUserByEmailIncludingDeletedForUpdate(ctx, email)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.User{}, domain.ErrNotFound
		}
		return domain.User{}, err
	}
	return mapUser(u), nil
}

func (t *pgxTx) RestoreSoftDeletedUser(ctx context.Context, userID, passwordHash string) (domain.User, error) {
	id, err := parseUUID(userID)
	if err != nil {
		return domain.User{}, err
	}
	u, err := t.q.RestoreSoftDeletedUser(ctx, gen.RestoreSoftDeletedUserParams{
		ID:           id,
		PasswordHash: passwordHash,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.User{}, domain.ErrNotFound
		}
		return domain.User{}, err
	}
	return mapUser(u), nil
}

func (t *pgxTx) DeleteUser(ctx context.Context, userID string) error {
	id, err := parseUUID(userID)
	if err != nil {
		return err
	}
	// Lock the users row first to serialize against concurrent credit debits/refunds,
	// session reads, or re-signups.
	if err := t.q.SoftDeleteUser(ctx, id); err != nil {
		return err
	}
	if err := t.q.DeleteSessionsByUser(ctx, id); err != nil {
		return err
	}
	if err := t.q.DeleteInterviewsByUser(ctx, id); err != nil {
		return err
	}
	if err := t.q.DeleteJobsByUser(ctx, id); err != nil {
		return err
	}
	if err := t.q.DeleteResumesByUser(ctx, id); err != nil {
		return err
	}
	if err := t.q.DeleteIdempotencyKeysByUser(ctx, id); err != nil {
		return err
	}
	if err := t.q.DeleteLLMCacheByUser(ctx, id); err != nil {
		return err
	}
	if _, err := t.tx.Exec(ctx, "DELETE FROM river_job WHERE state IN ('available', 'scheduled', 'retryable', 'pending') AND args ->> 'user_id' = $1", userID); err != nil {
		return err
	}
	return t.q.AnonymizeCreditLedgerByUser(ctx, uuid.NullUUID{UUID: id, Valid: true})
}

func (t *pgxTx) HardDeleteUser(ctx context.Context, userID string) error {
	id, err := parseUUID(userID)
	if err != nil {
		return err
	}
	return t.q.HardDeleteUser(ctx, id)
}

func (t *pgxTx) DebitUserCredits(ctx context.Context, userID string, cost int) (int, error) {
	id, err := parseUUID(userID)
	if err != nil {
		return 0, err
	}
	bal, err := t.q.DebitUserCredits(ctx, gen.DebitUserCreditsParams{
		ID:            id,
		CreditBalance: int32(cost),
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, domain.ErrInsufficientCredits
		}
		return 0, err
	}
	return int(bal), nil
}

func (t *pgxTx) CreditUserBalance(ctx context.Context, userID string, amount int) (int, error) {
	id, err := parseUUID(userID)
	if err != nil {
		return 0, err
	}
	bal, err := t.q.CreditUserBalance(ctx, gen.CreditUserBalanceParams{
		ID:            id,
		CreditBalance: int32(amount),
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, domain.ErrNotFound
		}
		return 0, err
	}
	return int(bal), nil
}

func (t *pgxTx) InsertCreditLedger(ctx context.Context, id string, userID *string, delta int, kind domain.LedgerKind, referenceID string, note string) (bool, error) {
	lid, err := parseUUID(id)
	if err != nil {
		return false, err
	}
	rid, err := parseUUID(referenceID)
	if err != nil {
		return false, err
	}
	var nullUID uuid.NullUUID
	if userID != nil {
		uid, err := parseUUID(*userID)
		if err != nil {
			return false, err
		}
		nullUID = uuid.NullUUID{UUID: uid, Valid: true}
	}
	_, err = t.q.InsertCreditLedger(ctx, gen.InsertCreditLedgerParams{
		ID:          lid,
		UserID:      nullUID,
		Delta:       int32(delta),
		Kind:        string(kind),
		ReferenceID: rid,
		Note:        note,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

func (t *pgxTx) IncrementDailyUsageIfUnderCap(ctx context.Context, resource string, cap int) (int, error) {
	if cap <= 0 {
		return 0, domain.ErrDailyCapReached
	}
	count, err := t.q.IncrementDailyUsageIfUnderCap(ctx, gen.IncrementDailyUsageIfUnderCapParams{
		Resource: resource,
		Cap:      int32(cap),
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, domain.ErrDailyCapReached
		}
		return 0, err
	}
	return int(count), nil
}

func (t *pgxTx) TryInsertIdempotencyKey(ctx context.Context, userID, key, requestHash string) (bool, domain.IdempotencyRecord, error) {
	uid, err := parseUUID(userID)
	if err != nil {
		return false, domain.IdempotencyRecord{}, err
	}
	row, err := t.q.InsertIdempotencyKey(ctx, gen.InsertIdempotencyKeyParams{
		UserID:      uid,
		Key:         key,
		RequestHash: requestHash,
	})
	if err == nil {
		return true, mapIdempotency(row), nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return false, domain.IdempotencyRecord{}, err
	}
	existing, err := t.q.GetIdempotencyKey(ctx, gen.GetIdempotencyKeyParams{
		UserID: uid,
		Key:    key,
	})
	if err != nil {
		return false, domain.IdempotencyRecord{}, err
	}
	return false, mapIdempotency(existing), nil
}

func (t *pgxTx) CompleteIdempotencyKey(ctx context.Context, userID, key string, status int, body []byte) error {
	uid, err := parseUUID(userID)
	if err != nil {
		return err
	}
	return t.q.CompleteIdempotencyKey(ctx, gen.CompleteIdempotencyKeyParams{
		UserID:         uid,
		Key:            key,
		ResponseStatus: pgtype.Int4{Int32: int32(status), Valid: true},
		ResponseBody:   body,
	})
}

func (t *pgxTx) CreateJob(ctx context.Context, job domain.Job) (domain.Job, error) {
	id, err := parseUUID(job.ID)
	if err != nil {
		return domain.Job{}, err
	}
	uid, err := parseUUID(job.UserID)
	if err != nil {
		return domain.Job{}, err
	}
	rid, err := parseUUID(job.ResumeID)
	if err != nil {
		return domain.Job{}, err
	}
	var riverID pgtype.Int8
	if job.RiverJobID != nil {
		riverID = pgtype.Int8{Int64: *job.RiverJobID, Valid: true}
	}
	row, err := t.q.CreateJob(ctx, gen.CreateJobParams{
		ID:         id,
		UserID:     uid,
		ResumeID:   rid,
		RiverJobID: riverID,
		ActionType: string(job.ActionType),
		Status:     string(job.Status),
	})
	if err != nil {
		return domain.Job{}, err
	}
	return mapJob(row), nil
}

func (t *pgxTx) FailJob(ctx context.Context, jobID, errMsg string) (bool, error) {
	jid, err := parseUUID(jobID)
	if err != nil {
		return false, err
	}
	rows, err := t.q.FailJob(ctx, gen.FailJobParams{
		ID:           jid,
		ErrorMessage: errMsg,
	})
	return rows > 0, err
}

func (t *pgxTx) CreateInterview(ctx context.Context, interview domain.Interview) (domain.Interview, error) {
	id, err := parseUUID(interview.ID)
	if err != nil {
		return domain.Interview{}, err
	}
	uid, err := parseUUID(interview.UserID)
	if err != nil {
		return domain.Interview{}, err
	}
	rid, err := parseUUID(interview.ResumeID)
	if err != nil {
		return domain.Interview{}, err
	}
	row, err := t.q.CreateInterview(ctx, gen.CreateInterviewParams{
		ID:              id,
		UserID:          uid,
		ResumeID:        rid,
		LivekitRoomName: interview.LiveKitRoomName,
		Status:          string(interview.Status),
	})
	if err != nil {
		return domain.Interview{}, err
	}
	return mapInterview(row), nil
}

func (t *pgxTx) TransitionInterviewStatus(ctx context.Context, interviewID string, from, to domain.InterviewStatus) (domain.Interview, bool, error) {
	iid, err := parseUUID(interviewID)
	if err != nil {
		return domain.Interview{}, false, err
	}
	row, err := t.q.TransitionInterviewStatus(ctx, gen.TransitionInterviewStatusParams{
		ID:       iid,
		Status:   string(from),
		Status_2: string(to),
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Interview{}, false, nil
		}
		return domain.Interview{}, false, err
	}
	return mapInterview(row), true, nil
}

func (t *pgxTx) ExpireUnstartedInterview(ctx context.Context, interviewID string) (domain.Interview, bool, error) {
	iid, err := parseUUID(interviewID)
	if err != nil {
		return domain.Interview{}, false, err
	}
	row, err := t.q.ExpireUnstartedInterview(ctx, iid)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Interview{}, false, nil
		}
		return domain.Interview{}, false, err
	}
	return mapInterview(row), true, nil
}

func (t *pgxTx) CompleteInterviewToFinalizing(ctx context.Context, interviewID string, transcript []byte, answerCount, durationSeconds int) (domain.Interview, bool, error) {
	iid, err := parseUUID(interviewID)
	if err != nil {
		return domain.Interview{}, false, err
	}
	row, err := t.q.CompleteInterviewToFinalizing(ctx, gen.CompleteInterviewToFinalizingParams{
		ID:              iid,
		Transcript:      transcript,
		AnswerCount:     int32(answerCount),
		DurationSeconds: int32(durationSeconds),
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Interview{}, false, nil
		}
		return domain.Interview{}, false, err
	}
	return mapInterview(row), true, nil
}

func (t *pgxTx) MoveLiveToFinalizing(ctx context.Context, interviewID string) (domain.Interview, bool, error) {
	iid, err := parseUUID(interviewID)
	if err != nil {
		return domain.Interview{}, false, err
	}
	row, err := t.q.MoveLiveToFinalizing(ctx, iid)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Interview{}, false, nil
		}
		return domain.Interview{}, false, err
	}
	return mapInterview(row), true, nil
}

func (t *pgxTx) FinalizeInterviewCompleted(ctx context.Context, interviewID string, scores []byte) (domain.Interview, bool, error) {
	iid, err := parseUUID(interviewID)
	if err != nil {
		return domain.Interview{}, false, err
	}
	row, err := t.q.FinalizeInterviewCompleted(ctx, gen.FinalizeInterviewCompletedParams{
		ID:               iid,
		EvaluationScores: scores,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Interview{}, false, nil
		}
		return domain.Interview{}, false, err
	}
	return mapInterview(row), true, nil
}

func (t *pgxTx) FinalizeInterviewAbandoned(ctx context.Context, interviewID string) (domain.Interview, bool, error) {
	iid, err := parseUUID(interviewID)
	if err != nil {
		return domain.Interview{}, false, err
	}
	row, err := t.q.FinalizeInterviewAbandoned(ctx, iid)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Interview{}, false, nil
		}
		return domain.Interview{}, false, err
	}
	return mapInterview(row), true, nil
}

func (t *pgxTx) EnqueueRoastOrImprove(ctx context.Context, jobID, userID, resumeID string, action domain.ActionType, traceparent string) (int64, error) {
	if t.riverClient == nil {
		return 0, errors.New("river client not initialized")
	}
	res, err := t.riverClient.InsertTx(ctx, t.tx, queue.RoastImproveArgs{
		JobID:       jobID,
		UserID:      userID,
		ResumeID:    resumeID,
		Action:      string(action),
		Traceparent: traceparent,
	}, nil)
	if err != nil {
		return 0, err
	}
	return res.Job.ID, nil
}

func (t *pgxTx) EnqueueInterviewWatchdog(ctx context.Context, interviewID string, delay time.Duration, traceparent string) error {
	if t.riverClient == nil {
		return errors.New("river client not initialized")
	}
	_, err := t.riverClient.InsertTx(ctx, t.tx, queue.InterviewWatchdogArgs{
		InterviewID: interviewID,
		Traceparent: traceparent,
	}, &river.InsertOpts{
		ScheduledAt: time.Now().UTC().Add(delay),
	})
	return err
}

func (t *pgxTx) EnqueueInterviewReaper(ctx context.Context, interviewID string, delay time.Duration, traceparent string) error {
	if t.riverClient == nil {
		return errors.New("river client not initialized")
	}
	_, err := t.riverClient.InsertTx(ctx, t.tx, queue.InterviewReaperArgs{
		InterviewID: interviewID,
		Traceparent: traceparent,
	}, &river.InsertOpts{
		ScheduledAt: time.Now().UTC().Add(delay),
	})
	return err
}

func (t *pgxTx) EnqueueFinalizeInterview(ctx context.Context, interviewID string, traceparent string) error {
	if t.riverClient == nil {
		return errors.New("river client not initialized")
	}
	_, err := t.riverClient.InsertTx(ctx, t.tx, queue.FinalizeInterviewArgs{
		InterviewID: interviewID,
		Traceparent: traceparent,
	}, nil)
	return err
}

func parseUUID(raw string) (uuid.UUID, error) {
	id, err := uuid.Parse(raw)
	if err != nil {
		return uuid.Nil, fmt.Errorf("%w: invalid uuid", domain.ErrValidation)
	}
	return id, nil
}

func mapUser(u gen.User) domain.User {
	var deletedAt *time.Time
	if u.DeletedAt.Valid {
		t := u.DeletedAt.Time
		deletedAt = &t
	}
	return domain.User{
		ID:            u.ID.String(),
		Email:         u.Email,
		PasswordHash:  u.PasswordHash,
		CreditBalance: int(u.CreditBalance),
		CreatedAt:     u.CreatedAt,
		DeletedAt:     deletedAt,
	}
}

func mapResume(r gen.Resume) domain.Resume {
	return domain.Resume{
		ID:            r.ID.String(),
		UserID:        r.UserID.String(),
		Title:         r.Title,
		ExtractedText: r.ExtractedText,
		ContentSHA256: r.ContentSha256,
		CreatedAt:     r.CreatedAt,
		ExpiresAt:     r.ExpiresAt,
	}
}

func mapIdempotency(k gen.IdempotencyKey) domain.IdempotencyRecord {
	var status *int
	if k.ResponseStatus.Valid {
		v := int(k.ResponseStatus.Int32)
		status = &v
	}
	return domain.IdempotencyRecord{
		UserID:         k.UserID.String(),
		Key:            k.Key,
		RequestHash:    k.RequestHash,
		ResponseStatus: status,
		ResponseBody:   k.ResponseBody,
		CreatedAt:      k.CreatedAt,
	}
}

func mapJob(j gen.Job) domain.Job {
	var riverID *int64
	if j.RiverJobID.Valid {
		v := j.RiverJobID.Int64
		riverID = &v
	}
	var completedAt *time.Time
	if j.CompletedAt.Valid {
		t := j.CompletedAt.Time
		completedAt = &t
	}
	return domain.Job{
		ID:            j.ID.String(),
		UserID:        j.UserID.String(),
		ResumeID:      j.ResumeID.String(),
		RiverJobID:    riverID,
		ActionType:    domain.ActionType(j.ActionType),
		Status:        domain.JobStatus(j.Status),
		ModelUsed:     j.ModelUsed,
		ResultPayload: j.ResultPayload,
		ErrorMessage:  j.ErrorMessage,
		CreatedAt:     j.CreatedAt,
		CompletedAt:   completedAt,
	}
}

func mapInterview(iv gen.Interview) domain.Interview {
	var liveAt *time.Time
	if iv.LiveAt.Valid {
		t := iv.LiveAt.Time
		liveAt = &t
	}
	var endedAt *time.Time
	if iv.EndedAt.Valid {
		t := iv.EndedAt.Time
		endedAt = &t
	}
	return domain.Interview{
		ID:               iv.ID.String(),
		UserID:           iv.UserID.String(),
		ResumeID:         iv.ResumeID.String(),
		LiveKitRoomName:  iv.LivekitRoomName,
		Status:           domain.InterviewStatus(iv.Status),
		Transcript:       iv.Transcript,
		EvaluationScores: iv.EvaluationScores,
		AnswerCount:      int(iv.AnswerCount),
		DurationSeconds:  int(iv.DurationSeconds),
		LiveAt:           liveAt,
		CreatedAt:        iv.CreatedAt,
		EndedAt:          endedAt,
	}
}

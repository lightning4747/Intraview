package postgres_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/bow/intraview/apps/api/internal/domain"
	pgstore "github.com/bow/intraview/apps/api/internal/infrastructure/postgres"
	"github.com/bow/intraview/apps/api/internal/infrastructure/postgres/gen"
)

func setupTestPostgres(t *testing.T) (*pgxpool.Pool, string) {
	t.Helper()
	ctx := context.Background()

	pgContainer, err := postgres.Run(ctx,
		"postgres:16-alpine",
		postgres.WithDatabase("intraview_test"),
		postgres.WithUsername("intraview"),
		postgres.WithPassword("intraview_test_pw"),
		postgres.BasicWaitStrategies(),
	)
	if err != nil {
		t.Fatalf("start postgres container: %v", err)
	}
	t.Cleanup(func() {
		if err := pgContainer.Terminate(context.Background()); err != nil {
			t.Logf("terminate postgres container: %v", err)
		}
	})

	connStr, err := pgContainer.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("connection string: %v", err)
	}

	db, err := sql.Open("pgx", connStr)
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	defer db.Close()

	if err := goose.SetDialect("postgres"); err != nil {
		t.Fatalf("set dialect: %v", err)
	}

	// Verify up -> down-to 0 -> up cycle.
	if err := goose.Up(db, "migrations"); err != nil {
		t.Fatalf("goose up 1: %v", err)
	}
	if err := goose.DownTo(db, "migrations", 0); err != nil {
		t.Fatalf("goose down-to 0: %v", err)
	}
	if err := goose.Up(db, "migrations"); err != nil {
		t.Fatalf("goose up 2: %v", err)
	}

	pool, err := pgxpool.New(ctx, connStr)
	if err != nil {
		t.Fatalf("pgxpool.New: %v", err)
	}
	t.Cleanup(pool.Close)

	return pool, connStr
}

func TestMigrationsAndSchemaInvariants(t *testing.T) {
	pool, _ := setupTestPostgres(t)
	ctx := context.Background()
	q := gen.New(pool)

	// Verify 00004_users_soft_delete.sql column and partial index exist.
	var colExists bool
	err := pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM information_schema.columns
			WHERE table_name = 'users' AND column_name = 'deleted_at'
		)
	`).Scan(&colExists)
	if err != nil || !colExists {
		t.Fatalf("users.deleted_at column check = %v, %v; want true, nil", colExists, err)
	}
	var idxExists bool
	err = pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM pg_indexes
			WHERE tablename = 'users' AND indexname = 'idx_users_deleted_at'
		)
	`).Scan(&idxExists)
	if err != nil || !idxExists {
		t.Fatalf("idx_users_deleted_at index check = %v, %v; want true, nil", idxExists, err)
	}

	userID := uuid.New()
	_, err = q.CreateUser(ctx, gen.CreateUserParams{
		ID:            userID,
		Email:         "alice@example.com",
		PasswordHash:  "argon2id$dummy",
		CreditBalance: 5,
	})
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}

	// 1. Debit succeeds when balance >= cost, fails with ErrNoRows when insufficient.
	bal, err := q.DebitUserCredits(ctx, gen.DebitUserCreditsParams{ID: userID, CreditBalance: 3})
	if err != nil || bal != 2 {
		t.Fatalf("DebitUserCredits(3) = %d, %v; want 2, nil", bal, err)
	}
	_, err = q.DebitUserCredits(ctx, gen.DebitUserCreditsParams{ID: userID, CreditBalance: 3})
	if !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("DebitUserCredits(3) with balance 2 = %v; want pgx.ErrNoRows", err)
	}

	// 2. Ledger UNIQUE(reference_id, kind) prevents double refund.
	refID := uuid.New()
	_, err = q.InsertCreditLedger(ctx, gen.InsertCreditLedgerParams{
		ID:          uuid.New(),
		UserID:      uuid.NullUUID{UUID: userID, Valid: true},
		Delta:       3,
		Kind:        "refund",
		ReferenceID: refID,
		Note:        "first refund",
	})
	if err != nil {
		t.Fatalf("first InsertCreditLedger refund: %v", err)
	}
	_, err = q.InsertCreditLedger(ctx, gen.InsertCreditLedgerParams{
		ID:          uuid.New(),
		UserID:      uuid.NullUUID{UUID: userID, Valid: true},
		Delta:       3,
		Kind:        "refund",
		ReferenceID: refID,
		Note:        "duplicate refund",
	})
	if !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("duplicate InsertCreditLedger refund = %v; want pgx.ErrNoRows", err)
	}

	// 3. Atomic daily cap stops at cap=2 and blocks cap=0 immediately.
	if _, err := q.IncrementDailyUsageIfUnderCap(ctx, gen.IncrementDailyUsageIfUnderCapParams{
		Resource: "roast-zero",
		Cap:      0,
	}); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("IncrementDailyUsageIfUnderCap cap=0 = %v; want pgx.ErrNoRows", err)
	}
	for i := 1; i <= 2; i++ {
		cnt, err := q.IncrementDailyUsageIfUnderCap(ctx, gen.IncrementDailyUsageIfUnderCapParams{
			Resource: "roast",
			Cap:      2,
		})
		if err != nil || int(cnt) != i {
			t.Fatalf("IncrementDailyUsageIfUnderCap #%d = %d, %v; want %d, nil", i, cnt, err, i)
		}
	}
	_, err = q.IncrementDailyUsageIfUnderCap(ctx, gen.IncrementDailyUsageIfUnderCapParams{
		Resource: "roast",
		Cap:      2,
	})
	if !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("IncrementDailyUsageIfUnderCap over cap = %v; want pgx.ErrNoRows", err)
	}

	// 4. HardDeleteUser cascades PII tables and sets credit_ledger.user_id to NULL.
	resumeID := uuid.New()
	_, err = q.CreateResume(ctx, gen.CreateResumeParams{
		ID:            resumeID,
		UserID:        userID,
		Title:         "cv.pdf",
		ExtractedText: "confidential resume",
		ContentSha256: "abc",
		ExpiresAt:     time.Now().Add(7 * 24 * time.Hour),
	})
	if err != nil {
		t.Fatalf("CreateResume: %v", err)
	}

	if err := q.HardDeleteUser(ctx, userID); err != nil {
		t.Fatalf("HardDeleteUser: %v", err)
	}

	_, err = q.GetResumeByID(ctx, gen.GetResumeByIDParams{ID: resumeID, UserID: userID})
	if !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("GetResumeByID after HardDeleteUser = %v; want pgx.ErrNoRows", err)
	}

	var nullUserID uuid.NullUUID
	err = pool.QueryRow(ctx, "SELECT user_id FROM credit_ledger WHERE reference_id = $1 AND kind = 'refund'", refID).Scan(&nullUserID)
	if err != nil || nullUserID.Valid {
		t.Fatalf("credit_ledger.user_id after HardDeleteUser = %+v, %v; want NULL", nullUserID, err)
	}
}

func TestSoftDeleteRestoreAndHardDeleteExpiredUsers(t *testing.T) {
	pool, _ := setupTestPostgres(t)
	ctx := context.Background()
	q := gen.New(pool)
	store := pgstore.NewStore(pool)

	userID := uuid.New()
	email := "softdelete@example.com"
	_, err := q.CreateUser(ctx, gen.CreateUserParams{
		ID:            userID,
		Email:         email,
		PasswordHash:  "argon2id$initial",
		CreditBalance: 5,
	})
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}

	tokenHash := []byte("session-token-hash-softdelete")
	_, err = q.CreateSession(ctx, gen.CreateSessionParams{
		TokenHash:  tokenHash,
		UserID:     userID,
		ExpiresAt:  time.Now().UTC().Add(24 * time.Hour),
		LastSeenAt: time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}

	resumeID := uuid.New()
	_, err = q.CreateResume(ctx, gen.CreateResumeParams{
		ID:            resumeID,
		UserID:        userID,
		Title:         "resume.pdf",
		ExtractedText: "private resume text",
		ContentSha256: "sha-softdelete",
		ExpiresAt:     time.Now().UTC().Add(7 * 24 * time.Hour),
	})
	if err != nil {
		t.Fatalf("CreateResume: %v", err)
	}

	_, err = q.CreateJob(ctx, gen.CreateJobParams{
		ID:         uuid.New(),
		UserID:     userID,
		ResumeID:   resumeID,
		ActionType: "roast",
		Status:     "PENDING",
	})
	if err != nil {
		t.Fatalf("CreateJob: %v", err)
	}

	_, err = q.CreateInterview(ctx, gen.CreateInterviewParams{
		ID:              uuid.New(),
		UserID:          userID,
		ResumeID:        resumeID,
		LivekitRoomName: "room-" + uuid.NewString(),
		Status:          "CREATED",
	})
	if err != nil {
		t.Fatalf("CreateInterview: %v", err)
	}

	_, err = q.InsertIdempotencyKey(ctx, gen.InsertIdempotencyKeyParams{
		UserID:      userID,
		Key:         "idem-1",
		RequestHash: "hash-1",
	})
	if err != nil {
		t.Fatalf("InsertIdempotencyKey: %v", err)
	}

	refID := uuid.New()
	_, err = q.InsertCreditLedger(ctx, gen.InsertCreditLedgerParams{
		ID:          uuid.New(),
		UserID:      uuid.NullUUID{UUID: userID, Valid: true},
		Delta:       5,
		Kind:        "grant",
		ReferenceID: refID,
		Note:        "initial grant",
	})
	if err != nil {
		t.Fatalf("InsertCreditLedger: %v", err)
	}

	// Soft-delete atomically wipes child tables, zeroes credits/password, retains email.
	if err := store.DeleteUser(ctx, userID.String()); err != nil {
		t.Fatalf("store.DeleteUser: %v", err)
	}
	// Idempotent second call succeeds.
	if err := store.DeleteUser(ctx, userID.String()); err != nil {
		t.Fatalf("second store.DeleteUser: %v", err)
	}

	// Active-only lookups exclude soft-deleted users.
	if _, err := store.GetUserByEmail(ctx, email); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("GetUserByEmail after soft-delete = %v; want ErrNotFound", err)
	}
	if _, err := store.GetUserByID(ctx, userID.String()); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("GetUserByID after soft-delete = %v; want ErrNotFound", err)
	}
	if _, _, err := store.GetSessionWithUser(ctx, tokenHash); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("GetSessionWithUser after soft-delete = %v; want ErrUnauthorized", err)
	}

	// Debit & Credit balance fail on soft-deleted user.
	err = store.WithinTx(ctx, func(tx domain.Tx) error {
		if _, err := tx.DebitUserCredits(ctx, userID.String(), 1); !errors.Is(err, domain.ErrInsufficientCredits) {
			t.Fatalf("DebitUserCredits after soft-delete = %v; want ErrInsufficientCredits", err)
		}
		if _, err := tx.CreditUserBalance(ctx, userID.String(), 1); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("CreditUserBalance after soft-delete = %v; want ErrNotFound", err)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("WithinTx debit/credit checks: %v", err)
	}

	// Verify child tables wiped and ledger anonymized.
	for _, tbl := range []string{"sessions", "interviews", "jobs", "resumes", "idempotency_keys"} {
		var cnt int
		if err := pool.QueryRow(ctx, "SELECT count(*) FROM "+tbl+" WHERE user_id = $1", userID).Scan(&cnt); err != nil {
			t.Fatalf("count %s: %v", tbl, err)
		}
		if cnt != 0 {
			t.Fatalf("%s count after soft-delete = %d; want 0", tbl, cnt)
		}
	}
	var ledgerUser uuid.NullUUID
	if err := pool.QueryRow(ctx, "SELECT user_id FROM credit_ledger WHERE reference_id = $1 AND kind = 'grant'", refID).Scan(&ledgerUser); err != nil || ledgerUser.Valid {
		t.Fatalf("credit_ledger.user_id after soft-delete = %+v, %v; want NULL", ledgerUser, err)
	}

	// Verify email, deleted_at, credit_balance=0, password_hash='' on users row, then restore.
	err = store.WithinTx(ctx, func(tx domain.Tx) error {
		u, err := tx.GetUserByEmailIncludingDeletedForUpdate(ctx, email)
		if err != nil {
			return err
		}
		if u.DeletedAt == nil || u.CreditBalance != 0 || u.PasswordHash != "" {
			t.Fatalf("soft-deleted user = %+v; want DeletedAt!=nil, CreditBalance=0, PasswordHash=''", u)
		}
		restored, err := tx.RestoreSoftDeletedUser(ctx, u.ID, "argon2id$restored")
		if err != nil {
			return err
		}
		if restored.DeletedAt != nil || restored.CreditBalance != 0 || restored.PasswordHash != "argon2id$restored" {
			t.Fatalf("restored user = %+v; want DeletedAt=nil, CreditBalance=0, new password", restored)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("WithinTx restore: %v", err)
	}

	if _, err := store.GetUserByEmail(ctx, email); err != nil {
		t.Fatalf("GetUserByEmail after restore: %v", err)
	}

	// Verify HardDeleteExpiredUsers deletes only >30-day soft-deleted rows.
	recentID := uuid.New()
	expiredID := uuid.New()
	for _, uid := range []uuid.UUID{recentID, expiredID} {
		if _, err := q.CreateUser(ctx, gen.CreateUserParams{
			ID:            uid,
			Email:         uid.String() + "@example.com",
			PasswordHash:  "",
			CreditBalance: 0,
		}); err != nil {
			t.Fatalf("CreateUser %s: %v", uid, err)
		}
	}
	if _, err := pool.Exec(ctx, "UPDATE users SET deleted_at = now() - interval '29 days' WHERE id = $1", recentID); err != nil {
		t.Fatalf("backdate recent soft-delete: %v", err)
	}
	if _, err := pool.Exec(ctx, "UPDATE users SET deleted_at = now() - interval '31 days' WHERE id = $1", expiredID); err != nil {
		t.Fatalf("backdate expired soft-delete: %v", err)
	}

	deletedCount, err := q.HardDeleteExpiredUsers(ctx)
	if err != nil {
		t.Fatalf("HardDeleteExpiredUsers: %v", err)
	}
	if deletedCount != 1 {
		t.Fatalf("HardDeleteExpiredUsers deleted = %d; want 1", deletedCount)
	}

	var activeExists, recentExists, expiredExists bool
	_ = pool.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM users WHERE id = $1)", userID).Scan(&activeExists)
	_ = pool.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM users WHERE id = $1)", recentID).Scan(&recentExists)
	_ = pool.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM users WHERE id = $1)", expiredID).Scan(&expiredExists)
	if !activeExists || !recentExists || expiredExists {
		t.Fatalf("existence after HardDeleteExpiredUsers: active=%v recent=%v expired=%v; want true, true, false", activeExists, recentExists, expiredExists)
	}
}

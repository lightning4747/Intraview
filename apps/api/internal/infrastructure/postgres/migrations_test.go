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

	userID := uuid.New()
	_, err := q.CreateUser(ctx, gen.CreateUserParams{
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

	// 3. Atomic daily cap stops at cap=2.
	for i := 1; i <= 2; i++ {
		cnt, err := q.IncrementDailyUsageIfUnderCap(ctx, gen.IncrementDailyUsageIfUnderCapParams{
			Resource: "roast",
			Count:    2,
		})
		if err != nil || int(cnt) != i {
			t.Fatalf("IncrementDailyUsageIfUnderCap #%d = %d, %v; want %d, nil", i, cnt, err, i)
		}
	}
	_, err = q.IncrementDailyUsageIfUnderCap(ctx, gen.IncrementDailyUsageIfUnderCapParams{
		Resource: "roast",
		Count:    2,
	})
	if !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("IncrementDailyUsageIfUnderCap over cap = %v; want pgx.ErrNoRows", err)
	}

	// 4. DeleteUser cascades PII tables and sets credit_ledger.user_id to NULL.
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

	if err := q.DeleteUser(ctx, userID); err != nil {
		t.Fatalf("DeleteUser: %v", err)
	}

	_, err = q.GetResumeByID(ctx, gen.GetResumeByIDParams{ID: resumeID, UserID: userID})
	if !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("GetResumeByID after DeleteUser = %v; want pgx.ErrNoRows", err)
	}

	var nullUserID uuid.NullUUID
	err = pool.QueryRow(ctx, "SELECT user_id FROM credit_ledger WHERE reference_id = $1 AND kind = 'refund'", refID).Scan(&nullUserID)
	if err != nil || nullUserID.Valid {
		t.Fatalf("credit_ledger.user_id after DeleteUser = %+v, %v; want NULL", nullUserID, err)
	}
}

package testkit

import (
	"context"
	"database/sql"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/bow/intraview/apps/api/internal/infrastructure/postgres/gen"
)

// PostgresHarness wraps a real Testcontainers PostgreSQL 16 instance with all Goose migrations applied.
type PostgresHarness struct {
	ConnString string
	Pool       *pgxpool.Pool
	Queries    *gen.Queries
}

func migrationsDir() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", "infrastructure", "postgres", "migrations"))
}

// StartPostgres starts an isolated postgres:16-alpine container, runs goose up, and cleans up on t.Cleanup.
func StartPostgres(t *testing.T) *PostgresHarness {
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
		t.Fatalf("set goose dialect: %v", err)
	}
	if err := goose.Up(db, migrationsDir()); err != nil {
		t.Fatalf("goose up: %v", err)
	}

	pool, err := pgxpool.New(ctx, connStr)
	if err != nil {
		t.Fatalf("pgxpool.New: %v", err)
	}
	t.Cleanup(pool.Close)

	return &PostgresHarness{
		ConnString: connStr,
		Pool:       pool,
		Queries:    gen.New(pool),
	}
}

// ResetDB truncates all domain and River tables cleanly between tests on a shared container.
func (h *PostgresHarness) ResetDB(t *testing.T) {
	t.Helper()
	_, err := h.Pool.Exec(context.Background(), `
		TRUNCATE TABLE
			interviews,
			jobs,
			resumes,
			llm_cache,
			daily_usage,
			idempotency_keys,
			credit_ledger,
			sessions,
			users,
			river_job,
			river_leader,
			river_queue
		RESTART IDENTITY CASCADE;
	`)
	if err != nil {
		t.Fatalf("ResetDB: %v", err)
	}
}

// SeedUser inserts a deterministic user row for integration tests.
func (h *PostgresHarness) SeedUser(t *testing.T, email string, credits int32) gen.User {
	t.Helper()
	u, err := h.Queries.CreateUser(context.Background(), gen.CreateUserParams{
		ID:            uuid.New(),
		Email:         email,
		PasswordHash:  "$argon2id$v=19$m=65536,t=1,p=4$c2FsdHNhbHRzYWx0$aGFzaGhhc2g",
		CreditBalance: credits,
	})
	if err != nil {
		t.Fatalf("SeedUser: %v", err)
	}
	return u
}

// SeedResume inserts a deterministic resume row expiring in 7 days.
func (h *PostgresHarness) SeedResume(t *testing.T, userID uuid.UUID, title, text string) gen.Resume {
	t.Helper()
	r, err := h.Queries.CreateResume(context.Background(), gen.CreateResumeParams{
		ID:            uuid.New(),
		UserID:        userID,
		Title:         title,
		ExtractedText: text,
		ContentSha256: "deadbeef",
		ExpiresAt:     time.Now().UTC().Add(7 * 24 * time.Hour),
	})
	if err != nil {
		t.Fatalf("SeedResume: %v", err)
	}
	return r
}

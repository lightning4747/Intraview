package postgres_test

import (
	"context"
	"testing"

	"github.com/bow/intraview/apps/api/internal/infrastructure/postgres"
	"github.com/bow/intraview/apps/api/internal/testkit"
)

func TestHarnessSmoke_StartResetAndSeed(t *testing.T) {
	h := testkit.StartPostgres(t)
	u := h.SeedUser(t, "harness@example.com", 5)
	r := h.SeedResume(t, u.ID, "cv.pdf", "Senior Go Engineer")

	store := postgres.NewStore(h.Pool)
	got, err := store.GetResumeByID(context.Background(), r.ID.String(), u.ID.String())
	if err != nil {
		t.Fatalf("GetResumeByID: %v", err)
	}
	if got.Title != "cv.pdf" {
		t.Fatalf("title = %q, want cv.pdf", got.Title)
	}

	h.ResetDB(t)
	if _, err := store.GetUserByID(context.Background(), u.ID.String()); err == nil {
		t.Fatal("expected user to be truncated after ResetDB")
	}
}

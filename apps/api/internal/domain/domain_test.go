package domain_test

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bow/intraview/apps/api/internal/domain"
)

func TestDomainStdlibOnly(t *testing.T) {
	fset := token.NewFileSet()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, filepath.Clean(name), nil, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("ParseFile %s: %v", name, err)
		}
		for _, imp := range f.Imports {
			path := strings.Trim(imp.Path.Value, `"`)
			if strings.Contains(path, ".") {
				t.Fatalf("domain file %s imports non-stdlib package %q", name, path)
			}
		}
	}
}

func TestCreditCostAndLedgerValidation(t *testing.T) {
	cases := []struct {
		action domain.ActionType
		want   int
		ok     bool
	}{
		{domain.ActionRoast, 1, true},
		{domain.ActionImprove, 1, true},
		{domain.ActionInterview, 3, true},
		{domain.ActionType("unknown"), 0, false},
	}
	for _, tc := range cases {
		got, err := domain.CreditCost(tc.action)
		if (err == nil) != tc.ok || got != tc.want {
			t.Errorf("CreditCost(%q) = (%d, %v), want (%d, ok=%v)", tc.action, got, err, tc.want, tc.ok)
		}
	}

	if err := domain.ValidateLedgerDelta(domain.LedgerKindDebit, -1); err != nil {
		t.Errorf("valid debit failed: %v", err)
	}
	if err := domain.ValidateLedgerDelta(domain.LedgerKindDebit, 1); err == nil {
		t.Error("positive debit delta should fail")
	}
	if err := domain.ValidateLedgerDelta(domain.LedgerKindRefund, 3); err != nil {
		t.Errorf("valid refund failed: %v", err)
	}
	if err := domain.ValidateLedgerDelta(domain.LedgerKindRefund, 0); err == nil {
		t.Error("zero refund delta should fail")
	}
	if err := domain.ValidateLedgerDelta(domain.LedgerKindGrant, 5); err != nil {
		t.Errorf("valid grant failed: %v", err)
	}
}

func TestInterviewStateMachine(t *testing.T) {
	allStatuses := []domain.InterviewStatus{
		domain.InterviewCreated,
		domain.InterviewWaitingForWorker,
		domain.InterviewLive,
		domain.InterviewFailedNoWorker,
		domain.InterviewFinalizing,
		domain.InterviewCompleted,
		domain.InterviewAbandonedDisconn,
		domain.InterviewRefunded,
	}

	validEdges := map[string]bool{
		"CREATED->WAITING_FOR_WORKER":          true,
		"CREATED->FAILED_NO_WORKER":            true,
		"WAITING_FOR_WORKER->LIVE":             true,
		"WAITING_FOR_WORKER->FAILED_NO_WORKER": true,
		"LIVE->FINALIZING":                     true,
		"FAILED_NO_WORKER->REFUNDED":           true,
		"FINALIZING->COMPLETED":                true,
		"FINALIZING->ABANDONED_DISCONNECT":     true,
		"ABANDONED_DISCONNECT->REFUNDED":       true,
	}

	for _, from := range allStatuses {
		for _, to := range allStatuses {
			key := string(from) + "->" + string(to)
			got := domain.CanTransitionInterview(from, to)
			want := validEdges[key]
			if got != want {
				t.Errorf("CanTransitionInterview(%s, %s) = %v, want %v", from, to, got, want)
			}
		}
	}

	if got := domain.EvaluateInterviewOutcome(0); got != domain.InterviewAbandonedDisconn {
		t.Errorf("EvaluateInterviewOutcome(0) = %s, want ABANDONED_DISCONNECT", got)
	}
	if got := domain.EvaluateInterviewOutcome(1); got != domain.InterviewCompleted {
		t.Errorf("EvaluateInterviewOutcome(1) = %s, want COMPLETED", got)
	}
}

func TestJobStateMachineAndClamping(t *testing.T) {
	if !domain.CanTransitionJob(domain.JobStatusPending, domain.JobStatusProcessing) {
		t.Error("PENDING -> PROCESSING should be valid")
	}
	if !domain.CanTransitionJob(domain.JobStatusProcessing, domain.JobStatusCompleted) {
		t.Error("PROCESSING -> COMPLETED should be valid")
	}
	if domain.CanTransitionJob(domain.JobStatusCompleted, domain.JobStatusFailed) {
		t.Error("COMPLETED -> FAILED should be invalid")
	}
	if domain.CanTransitionJob(domain.JobStatusFailed, domain.JobStatusCompleted) {
		t.Error("FAILED -> COMPLETED should be invalid")
	}

	if got := domain.ClampScore(-5, 1, 10); got != 1 {
		t.Errorf("ClampScore(-5) = %d, want 1", got)
	}
	if got := domain.ClampScore(99, 1, 10); got != 10 {
		t.Errorf("ClampScore(99) = %d, want 10", got)
	}
}

func TestDisposableEmail(t *testing.T) {
	if !domain.IsDisposableEmail("spammer@mailinator.com") {
		t.Error("expected mailinator.com to be blocked")
	}
	if !domain.IsDisposableEmail("User@YOPMAIL.COM") {
		t.Error("expected case-insensitive yopmail.com to be blocked")
	}
	if domain.IsDisposableEmail("alice@gmail.com") {
		t.Error("expected gmail.com to be allowed")
	}
}

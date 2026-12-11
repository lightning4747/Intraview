package domain

import "fmt"

const StartingCredits = 5

type ActionType string

const (
	ActionRoast     ActionType = "roast"
	ActionImprove   ActionType = "improve"
	ActionInterview ActionType = "interview"
)

func (a ActionType) Valid() bool {
	switch a {
	case ActionRoast, ActionImprove, ActionInterview:
		return true
	default:
		return false
	}
}

func CreditCost(action ActionType) (int, error) {
	switch action {
	case ActionRoast:
		return 1, nil
	case ActionImprove:
		return 1, nil
	case ActionInterview:
		return 3, nil
	default:
		return 0, fmt.Errorf("%w: unknown action %q", ErrValidation, action)
	}
}

type LedgerKind string

const (
	LedgerKindDebit  LedgerKind = "debit"
	LedgerKindRefund LedgerKind = "refund"
	LedgerKindGrant  LedgerKind = "grant"
)

func ValidateLedgerDelta(kind LedgerKind, delta int) error {
	switch kind {
	case LedgerKindDebit:
		if delta >= 0 {
			return fmt.Errorf("%w: debit delta must be negative", ErrValidation)
		}
		return nil
	case LedgerKindRefund, LedgerKindGrant:
		if delta <= 0 {
			return fmt.Errorf("%w: %s delta must be positive", ErrValidation, kind)
		}
		return nil
	default:
		return fmt.Errorf("%w: unknown ledger kind %q", ErrValidation, kind)
	}
}

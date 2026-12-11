package application

import (
	"context"

	"github.com/google/uuid"

	"github.com/bow/intraview/apps/api/internal/domain"
)

// RefundTx is the single idempotent refund path. It relies on
// UNIQUE(reference_id, kind) in credit_ledger so a reference can be
// refunded at most once regardless of which liveness signal triggers it.
func RefundTx(ctx context.Context, tx domain.Tx, referenceID, userID string, amount int, note string) (bool, error) {
	if err := domain.ValidateLedgerDelta(domain.LedgerKindRefund, amount); err != nil {
		return false, err
	}
	inserted, err := tx.InsertCreditLedger(
		ctx,
		uuid.NewString(),
		&userID,
		amount,
		domain.LedgerKindRefund,
		referenceID,
		note,
	)
	if err != nil {
		return false, err
	}
	if !inserted {
		return false, nil
	}
	if _, err := tx.CreditUserBalance(ctx, userID, amount); err != nil {
		return false, err
	}
	return true, nil
}

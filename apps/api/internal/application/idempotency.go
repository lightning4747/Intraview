package application

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/google/uuid"

	"github.com/bow/intraview/apps/api/internal/domain"
)

func HashRequest(parts ...string) string {
	h := sha256.New()
	for _, p := range parts {
		h.Write([]byte(p))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}

type IdempotentOutcome struct {
	Replayed bool
	Status   int
	Body     []byte
}

// runIdempotentDebitTx executes the Architecture.md section 5 single-TX pattern:
// idempotency insert/check -> atomic daily cap -> credit debit -> debit ledger -> callback -> store response.
func runIdempotentDebitTx(
	ctx context.Context,
	store domain.Store,
	userID string,
	idempotencyKey string,
	requestHash string,
	resource string,
	dailyCap int,
	cost int,
	referenceID string,
	ledgerNote string,
	work func(tx domain.Tx) (status int, body any, err error),
) (IdempotentOutcome, error) {
	if idempotencyKey == "" || len(idempotencyKey) > 128 {
		return IdempotentOutcome{}, fmt.Errorf("%w: Idempotency-Key header is required (1-128 chars)", domain.ErrValidation)
	}

	var out IdempotentOutcome
	err := store.WithinTx(ctx, func(tx domain.Tx) error {
		inserted, existing, err := tx.TryInsertIdempotencyKey(ctx, userID, idempotencyKey, requestHash)
		if err != nil {
			return err
		}
		if !inserted {
			if existing.RequestHash != requestHash {
				return domain.ErrIdempotencyConflict
			}
			if existing.ResponseStatus == nil {
				return domain.ErrIdempotencyPending
			}
			out = IdempotentOutcome{
				Replayed: true,
				Status:   *existing.ResponseStatus,
				Body:     existing.ResponseBody,
			}
			return nil
		}

		if _, err := tx.IncrementDailyUsageIfUnderCap(ctx, resource, dailyCap); err != nil {
			return err
		}
		if _, err := tx.DebitUserCredits(ctx, userID, cost); err != nil {
			return err
		}
		if _, err := tx.InsertCreditLedger(
			ctx,
			uuid.NewString(),
			&userID,
			-cost,
			domain.LedgerKindDebit,
			referenceID,
			ledgerNote,
		); err != nil {
			return err
		}

		status, bodyObj, err := work(tx)
		if err != nil {
			return err
		}
		if status == 0 {
			status = http.StatusAccepted
		}
		rawBody, err := json.Marshal(bodyObj)
		if err != nil {
			return err
		}
		if err := tx.CompleteIdempotencyKey(ctx, userID, idempotencyKey, status, rawBody); err != nil {
			return err
		}
		out = IdempotentOutcome{
			Replayed: false,
			Status:   status,
			Body:     rawBody,
		}
		return nil
	})
	return out, err
}

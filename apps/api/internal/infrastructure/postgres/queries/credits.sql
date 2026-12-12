-- name: InsertCreditLedger :one
INSERT INTO credit_ledger (id, user_id, delta, kind, reference_id, note)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (reference_id, kind) DO NOTHING
RETURNING id, user_id, delta, kind, reference_id, note, created_at;

-- name: ListCreditLedgerByUser :many
SELECT id, user_id, delta, kind, reference_id, note, created_at
FROM credit_ledger
WHERE user_id = $1
ORDER BY created_at DESC
LIMIT $2;

-- name: AnonymizeCreditLedgerByUser :exec
UPDATE credit_ledger
SET user_id = NULL
WHERE user_id = $1;

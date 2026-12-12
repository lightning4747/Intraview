-- name: InsertIdempotencyKey :one
INSERT INTO idempotency_keys (user_id, key, request_hash)
VALUES ($1, $2, $3)
ON CONFLICT (user_id, key) DO NOTHING
RETURNING user_id, key, request_hash, response_status, response_body, created_at;

-- name: GetIdempotencyKey :one
SELECT user_id, key, request_hash, response_status, response_body, created_at
FROM idempotency_keys
WHERE user_id = $1 AND key = $2;

-- name: CompleteIdempotencyKey :exec
UPDATE idempotency_keys
SET response_status = $3, response_body = $4
WHERE user_id = $1 AND key = $2;

-- name: DeleteExpiredIdempotencyKeys :execrows
DELETE FROM idempotency_keys
WHERE created_at < $1;

-- name: DeleteIdempotencyKeysByUser :exec
DELETE FROM idempotency_keys
WHERE user_id = $1;

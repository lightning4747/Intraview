-- name: CreateUser :one
INSERT INTO users (id, email, password_hash, credit_balance)
VALUES ($1, $2, $3, $4)
RETURNING id, email, password_hash, credit_balance, created_at, deleted_at;

-- name: GetUserByEmail :one
SELECT id, email, password_hash, credit_balance, created_at, deleted_at
FROM users
WHERE email = $1 AND deleted_at IS NULL;

-- name: GetUserByEmailIncludingDeletedForUpdate :one
SELECT id, email, password_hash, credit_balance, created_at, deleted_at
FROM users
WHERE email = $1
FOR UPDATE;

-- name: GetUserByID :one
SELECT id, email, password_hash, credit_balance, created_at, deleted_at
FROM users
WHERE id = $1 AND deleted_at IS NULL;

-- name: SoftDeleteUser :exec
UPDATE users
SET deleted_at = now(), credit_balance = 0, password_hash = ''
WHERE id = $1 AND deleted_at IS NULL;

-- name: RestoreSoftDeletedUser :one
UPDATE users
SET deleted_at = NULL, password_hash = $2, credit_balance = 0
WHERE id = $1 AND deleted_at IS NOT NULL
RETURNING id, email, password_hash, credit_balance, created_at, deleted_at;

-- name: HardDeleteUser :exec
DELETE FROM users
WHERE id = $1;

-- name: HardDeleteExpiredUsers :execrows
DELETE FROM users
WHERE deleted_at IS NOT NULL
  AND deleted_at < now() - interval '30 days';

-- name: DebitUserCredits :one
UPDATE users
SET credit_balance = credit_balance - $2
WHERE id = $1 AND credit_balance >= $2 AND deleted_at IS NULL
RETURNING credit_balance;

-- name: CreditUserBalance :one
UPDATE users
SET credit_balance = credit_balance + $2
WHERE id = $1 AND deleted_at IS NULL
RETURNING credit_balance;

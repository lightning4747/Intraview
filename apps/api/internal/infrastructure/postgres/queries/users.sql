-- name: CreateUser :one
INSERT INTO users (id, email, password_hash, credit_balance)
VALUES ($1, $2, $3, $4)
RETURNING id, email, password_hash, credit_balance, created_at;

-- name: GetUserByEmail :one
SELECT id, email, password_hash, credit_balance, created_at
FROM users
WHERE email = $1;

-- name: GetUserByID :one
SELECT id, email, password_hash, credit_balance, created_at
FROM users
WHERE id = $1;

-- name: DeleteUser :exec
DELETE FROM users
WHERE id = $1;

-- name: DebitUserCredits :one
UPDATE users
SET credit_balance = credit_balance - $2
WHERE id = $1 AND credit_balance >= $2
RETURNING credit_balance;

-- name: CreditUserBalance :one
UPDATE users
SET credit_balance = credit_balance + $2
WHERE id = $1
RETURNING credit_balance;

-- name: CreateSession :one
INSERT INTO sessions (token_hash, user_id, expires_at, last_seen_at)
VALUES ($1, $2, $3, $4)
RETURNING token_hash, user_id, expires_at, last_seen_at;

-- name: GetSessionWithUser :one
SELECT
    s.token_hash,
    s.user_id,
    s.expires_at,
    s.last_seen_at,
    u.email,
    u.credit_balance,
    u.created_at AS user_created_at
FROM sessions s
JOIN users u ON u.id = s.user_id
WHERE s.token_hash = $1 AND s.expires_at > now() AND u.deleted_at IS NULL;

-- name: TouchSession :exec
UPDATE sessions
SET expires_at = $2, last_seen_at = $3
WHERE token_hash = $1;

-- name: DeleteSession :exec
DELETE FROM sessions
WHERE token_hash = $1;

-- name: DeleteSessionsByUser :exec
DELETE FROM sessions
WHERE user_id = $1;

-- name: DeleteExpiredSessions :execrows
DELETE FROM sessions
WHERE expires_at <= now();

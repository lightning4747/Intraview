-- name: GetLLMCache :one
SELECT cache_key, user_id, result, expires_at
FROM llm_cache
WHERE cache_key = $1 AND user_id = $2 AND expires_at > now();

-- name: UpsertLLMCache :exec
INSERT INTO llm_cache (cache_key, user_id, result, expires_at)
VALUES ($1, $2, $3, $4)
ON CONFLICT (cache_key) DO UPDATE
SET user_id = EXCLUDED.user_id, result = EXCLUDED.result, expires_at = EXCLUDED.expires_at;

-- name: DeleteLLMCacheByUser :exec
DELETE FROM llm_cache
WHERE user_id = $1;

-- name: DeleteExpiredLLMCache :execrows
DELETE FROM llm_cache
WHERE expires_at <= now();

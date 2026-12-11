-- name: GetLLMCache :one
SELECT cache_key, result, expires_at
FROM llm_cache
WHERE cache_key = $1 AND expires_at > now();

-- name: UpsertLLMCache :exec
INSERT INTO llm_cache (cache_key, result, expires_at)
VALUES ($1, $2, $3)
ON CONFLICT (cache_key) DO UPDATE
SET result = EXCLUDED.result, expires_at = EXCLUDED.expires_at;

-- name: DeleteExpiredLLMCache :execrows
DELETE FROM llm_cache
WHERE expires_at <= now();

-- name: CreateResume :one
INSERT INTO resumes (id, user_id, title, extracted_text, content_sha256, expires_at)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING id, user_id, title, extracted_text, content_sha256, created_at, expires_at;

-- name: GetResumeByID :one
SELECT id, user_id, title, extracted_text, content_sha256, created_at, expires_at
FROM resumes
WHERE id = $1 AND user_id = $2 AND expires_at > now();

-- name: ListResumesByUser :many
SELECT id, user_id, title, extracted_text, content_sha256, created_at, expires_at
FROM resumes
WHERE user_id = $1 AND expires_at > now()
ORDER BY created_at DESC
LIMIT 50;

-- name: DeleteExpiredResumes :execrows
DELETE FROM resumes
WHERE expires_at <= now();

-- name: DeleteResumesByUser :exec
DELETE FROM resumes
WHERE user_id = $1;

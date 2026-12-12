-- name: CreateJob :one
INSERT INTO jobs (id, user_id, resume_id, river_job_id, action_type, status)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING id, user_id, resume_id, river_job_id, action_type, status, model_used, result_payload, error_message, created_at, completed_at;

-- name: GetJobByID :one
SELECT id, user_id, resume_id, river_job_id, action_type, status, model_used, result_payload, error_message, created_at, completed_at
FROM jobs
WHERE id = $1 AND user_id = $2;

-- name: GetJobByIDInternal :one
SELECT id, user_id, resume_id, river_job_id, action_type, status, model_used, result_payload, error_message, created_at, completed_at
FROM jobs
WHERE id = $1;

-- name: SetJobProcessing :execrows
UPDATE jobs
SET status = 'PROCESSING'
WHERE id = $1 AND status IN ('PENDING', 'PROCESSING');

-- name: CompleteJob :execrows
UPDATE jobs
SET status = 'COMPLETED', model_used = $2, result_payload = $3, completed_at = now()
WHERE id = $1 AND status IN ('PENDING', 'PROCESSING');

-- name: FailJob :execrows
UPDATE jobs
SET status = 'FAILED', error_message = $2, completed_at = now()
WHERE id = $1 AND status IN ('PENDING', 'PROCESSING');

-- name: GetLatestCompletedJobsByResume :many
SELECT DISTINCT ON (action_type)
    action_type, result_payload
FROM jobs
WHERE resume_id = $1 AND user_id = $2 AND status = 'COMPLETED' AND result_payload IS NOT NULL
ORDER BY action_type, completed_at DESC NULLS LAST, created_at DESC;

-- name: ListLatestCompletedJobsByUser :many
SELECT DISTINCT ON (j.resume_id, j.action_type)
    j.resume_id, j.action_type, j.result_payload
FROM jobs j
INNER JOIN resumes r ON r.id = j.resume_id
WHERE j.user_id = $1 AND r.user_id = $1 AND r.expires_at > now()
  AND j.status = 'COMPLETED' AND j.result_payload IS NOT NULL
ORDER BY j.resume_id, j.action_type, j.completed_at DESC NULLS LAST, j.created_at DESC;

-- name: DeleteJobsByUser :exec
DELETE FROM jobs
WHERE user_id = $1;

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

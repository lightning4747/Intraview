-- name: CreateInterview :one
INSERT INTO interviews (id, user_id, resume_id, livekit_room_name, status)
VALUES ($1, $2, $3, $4, $5)
RETURNING id, user_id, resume_id, livekit_room_name, status, transcript, evaluation_scores, answer_count, duration_seconds, live_at, created_at, ended_at;

-- name: GetInterviewByID :one
SELECT id, user_id, resume_id, livekit_room_name, status, transcript, evaluation_scores, answer_count, duration_seconds, live_at, created_at, ended_at
FROM interviews
WHERE id = $1 AND user_id = $2;

-- name: GetInterviewByIDInternal :one
SELECT id, user_id, resume_id, livekit_room_name, status, transcript, evaluation_scores, answer_count, duration_seconds, live_at, created_at, ended_at
FROM interviews
WHERE id = $1;

-- name: GetInterviewByRoomName :one
SELECT id, user_id, resume_id, livekit_room_name, status, transcript, evaluation_scores, answer_count, duration_seconds, live_at, created_at, ended_at
FROM interviews
WHERE livekit_room_name = $1;

-- name: TransitionInterviewStatus :one
UPDATE interviews
SET status = $3
WHERE id = $1 AND status = $2
RETURNING id, user_id, resume_id, livekit_room_name, status, transcript, evaluation_scores, answer_count, duration_seconds, live_at, created_at, ended_at;

-- name: ExpireUnstartedInterview :one
UPDATE interviews
SET status = 'FAILED_NO_WORKER', ended_at = now()
WHERE id = $1 AND status IN ('CREATED', 'WAITING_FOR_WORKER')
RETURNING id, user_id, resume_id, livekit_room_name, status, transcript, evaluation_scores, answer_count, duration_seconds, live_at, created_at, ended_at;

-- name: MarkInterviewLive :one
UPDATE interviews
SET status = 'LIVE', live_at = now()
WHERE id = $1 AND status = 'WAITING_FOR_WORKER'
RETURNING id, user_id, resume_id, livekit_room_name, status, transcript, evaluation_scores, answer_count, duration_seconds, live_at, created_at, ended_at;

-- name: UpdateInterviewHeartbeat :execrows
UPDATE interviews
SET transcript = $2, answer_count = $3, duration_seconds = $4
WHERE id = $1 AND status = 'LIVE'
  AND (answer_count < $3 OR (answer_count = $3 AND duration_seconds <= $4));

-- name: CompleteInterviewToFinalizing :one
UPDATE interviews
SET status = 'FINALIZING',
    transcript = $2,
    answer_count = $3,
    duration_seconds = $4,
    ended_at = now()
WHERE id = $1 AND status = 'LIVE'
RETURNING id, user_id, resume_id, livekit_room_name, status, transcript, evaluation_scores, answer_count, duration_seconds, live_at, created_at, ended_at;

-- name: MoveLiveToFinalizing :one
UPDATE interviews
SET status = 'FINALIZING', ended_at = now()
WHERE id = $1 AND status = 'LIVE'
RETURNING id, user_id, resume_id, livekit_room_name, status, transcript, evaluation_scores, answer_count, duration_seconds, live_at, created_at, ended_at;

-- name: FinalizeInterviewCompleted :one
UPDATE interviews
SET status = 'COMPLETED', evaluation_scores = $2
WHERE id = $1 AND status = 'FINALIZING'
RETURNING id, user_id, resume_id, livekit_room_name, status, transcript, evaluation_scores, answer_count, duration_seconds, live_at, created_at, ended_at;

-- name: FinalizeInterviewAbandoned :one
UPDATE interviews
SET status = 'ABANDONED_DISCONNECT'
WHERE id = $1 AND status = 'FINALIZING'
RETURNING id, user_id, resume_id, livekit_room_name, status, transcript, evaluation_scores, answer_count, duration_seconds, live_at, created_at, ended_at;

-- name: DeleteInterviewsByUser :exec
DELETE FROM interviews
WHERE user_id = $1;

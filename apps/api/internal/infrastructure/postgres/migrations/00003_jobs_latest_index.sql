-- +goose Up
-- +goose StatementBegin
CREATE INDEX IF NOT EXISTS idx_jobs_resume_action_completed
    ON jobs(user_id, resume_id, action_type, completed_at DESC, created_at DESC)
    WHERE status = 'COMPLETED' AND result_payload IS NOT NULL;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX IF EXISTS idx_jobs_resume_action_completed;
-- +goose StatementEnd

-- +goose Up
-- +goose StatementBegin
DELETE FROM llm_cache;
ALTER TABLE llm_cache ADD COLUMN user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE;
CREATE INDEX idx_llm_cache_user_id ON llm_cache(user_id);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX IF EXISTS idx_llm_cache_user_id;
ALTER TABLE llm_cache DROP COLUMN IF EXISTS user_id;
-- +goose StatementEnd

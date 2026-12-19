-- +goose Up
-- Session titles and activity time for the session rail (spec 04, LIFE-01).
ALTER TABLE sessions
  ADD COLUMN IF NOT EXISTS title TEXT NOT NULL DEFAULT '',
  ADD COLUMN IF NOT EXISTS updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW();

UPDATE sessions SET updated_at = created_at;

CREATE INDEX IF NOT EXISTS idx_sessions_user_updated ON sessions (user_id, updated_at DESC);

-- +goose Down
DROP INDEX IF EXISTS idx_sessions_user_updated;
ALTER TABLE sessions
  DROP COLUMN IF EXISTS updated_at,
  DROP COLUMN IF EXISTS title;

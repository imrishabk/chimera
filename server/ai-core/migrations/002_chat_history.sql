-- 002_chat_history.sql
-- Chat history table used by langchain_postgres.PostgresChatMessageHistory.
-- Kept byte-compatible with the library's `acreate_tables` schema.

CREATE TABLE IF NOT EXISTS chat_history (
    id SERIAL PRIMARY KEY,
    session_id UUID NOT NULL,
    message JSONB NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_chat_history_session_id ON chat_history (session_id);

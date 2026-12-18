-- +goose Up
-- Agent runs, their steps, report artifacts and schedules (spec 10).
-- v1 has fixed templates ("research", "digest"), so runs and schedules
-- carry a kind instead of referencing a separate agents table.

CREATE TABLE runs (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  session_id UUID NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
  schedule_id UUID,
  kind TEXT NOT NULL CHECK (kind IN ('research', 'digest')),
  status TEXT NOT NULL CHECK (status IN ('queued', 'running', 'completed', 'failed', 'cancelled')),
  input TEXT NOT NULL,
  error TEXT NOT NULL DEFAULT '',
  artifact_id UUID,
  started_at TIMESTAMPTZ,
  finished_at TIMESTAMPTZ,
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_runs_user_created ON runs (user_id, created_at DESC);
CREATE INDEX idx_runs_session ON runs (session_id, created_at DESC);

CREATE TABLE run_steps (
  id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  run_id UUID NOT NULL REFERENCES runs(id) ON DELETE CASCADE,
  seq INT NOT NULL,
  kind TEXT NOT NULL,
  name TEXT NOT NULL DEFAULT '',
  content TEXT NOT NULL DEFAULT '',
  metadata JSONB NOT NULL DEFAULT '{}',
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  UNIQUE (run_id, seq)
);

CREATE TABLE artifacts (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  run_id UUID REFERENCES runs(id) ON DELETE SET NULL,
  session_id UUID NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
  user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  kind TEXT NOT NULL,
  title TEXT NOT NULL,
  content TEXT NOT NULL,
  sources JSONB NOT NULL DEFAULT '[]',
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_artifacts_session_created ON artifacts (session_id, created_at DESC);

CREATE TABLE schedules (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  session_id UUID NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
  kind TEXT NOT NULL DEFAULT 'digest' CHECK (kind IN ('research', 'digest')),
  input TEXT NOT NULL,
  cron TEXT NOT NULL,
  timezone TEXT NOT NULL DEFAULT 'UTC',
  enabled BOOLEAN NOT NULL DEFAULT true,
  consecutive_failures INT NOT NULL DEFAULT 0,
  next_run_at TIMESTAMPTZ,
  last_run_at TIMESTAMPTZ,
  last_status TEXT NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_schedules_due ON schedules (enabled, next_run_at);
CREATE INDEX idx_schedules_user ON schedules (user_id, created_at DESC);

ALTER TABLE runs ADD CONSTRAINT fk_runs_schedule
  FOREIGN KEY (schedule_id) REFERENCES schedules(id) ON DELETE SET NULL;

-- +goose Down
ALTER TABLE runs DROP CONSTRAINT IF EXISTS fk_runs_schedule;
DROP TABLE IF EXISTS schedules;
DROP TABLE IF EXISTS artifacts;
DROP TABLE IF EXISTS run_steps;
DROP TABLE IF EXISTS runs;

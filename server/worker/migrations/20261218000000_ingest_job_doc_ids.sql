-- +goose Up
-- Document IDs written to AI Core by each job, so a job can be deleted with
-- its vectors (spec 04, LIFE-03).
ALTER TABLE ingest_jobs ADD COLUMN IF NOT EXISTS doc_ids TEXT[] NOT NULL DEFAULT '{}';

-- +goose Down
ALTER TABLE ingest_jobs DROP COLUMN IF EXISTS doc_ids;

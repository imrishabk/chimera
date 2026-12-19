-- 001_rag_vec.sql
-- Vector store table used by langchain_postgres.PGVectorStore.
--
-- The embedding dimension is templated by the migration runner from EMBED_DIM.
-- Changing embedding models with a different dimension requires a new table
-- (and a re-ingest); there is no in-place dimension change.
--
-- Vector index trade-off (see docs/specs/08-ai-core-hardening.md):
--   * No vector index (default here): correct and simple for small data.
--   * vector(dim <= 2000) + HNSW: `USING hnsw (embedding vector_cosine_ops)`.
--   * dims 2001-4000: use halfvec + HNSW (pgvector >= 0.7) if needed.
-- The metadata indexes below are always safe and cover session-filtered scans.

CREATE EXTENSION IF NOT EXISTS vector;

CREATE TABLE IF NOT EXISTS rag_vec (
    langchain_id UUID PRIMARY KEY,
    content TEXT NOT NULL,
    embedding vector(${EMBED_DIM}) NOT NULL,
    session_id VARCHAR,
    source VARCHAR,
    source_type VARCHAR,
    doc_id VARCHAR,
    chunk_index INTEGER,
    langchain_metadata JSON
);

CREATE INDEX IF NOT EXISTS idx_rag_vec_session ON rag_vec (session_id);
CREATE INDEX IF NOT EXISTS idx_rag_vec_doc ON rag_vec (session_id, doc_id);

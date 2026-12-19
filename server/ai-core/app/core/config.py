from functools import lru_cache

from pydantic_settings import BaseSettings, SettingsConfigDict


class Settings(BaseSettings):
    model_config = SettingsConfigDict(
        env_file="../../.env", env_file_encoding="utf-8", extra="ignore"
    )

    # --- Runtime -----------------------------------------------------------
    app_env: str = "development"
    version: str = "0.1.0"

    # --- Provider / models -------------------------------------------------
    model_provider: str = "https://openrouter.ai/api/v1"
    provider_api_key: str = ""
    chat_model: str = "nvidia/nemotron-3-ultra-550b-a55b:free"
    chat_model_fallback: str = ""
    embed_model: str = "nvidia/nemotron-3-embed-1b:free"

    # Dimension of the vectors produced by ``embed_model``. Verified against
    # the ``rag_vec.embedding`` column at startup; a mismatch is fatal.
    embed_dim: int = 2048

    # --- Database ----------------------------------------------------------
    db_hostname: str = "127.0.0.1"
    db_username: str = "username"
    db_password: str = "password"
    db_database: str = "database"
    db_port: str = "5432"

    # --- Chunking / streaming ---------------------------------------------
    chunk_size: int = 1000
    chunk_overlap: int = 200
    stream_tokens_per_chunk: int = 15

    # --- gRPC --------------------------------------------------------------
    grpc_port: int = 50051
    grpc_max_message_bytes: int = 16 * 1024 * 1024
    grpc_max_ingest_sec: int = 120
    grpc_max_chat_sec: int = 300
    # None -> reflection is enabled unless APP_ENV == "production".
    grpc_reflection: bool | None = None
    # Empty disables authentication (development only).
    ai_core_shared_secret: str = ""

    # --- LLM resilience ----------------------------------------------------
    llm_timeout_sec: float = 60.0
    llm_max_retries: int = 2
    # 0 -> let the provider use the model default.
    llm_max_tokens: int = 0
    chat_history_max_messages: int = 50
    chat_max_input_tokens: int = 8000

    # --- Retrieval ---------------------------------------------------------
    rag_default_k: int = 4
    rag_max_k: int = 20
    rag_min_score: float = 0.0
    rag_max_context_chars: int = 12000
    rag_use_mmr: bool = False
    rag_mmr_lambda: float = 0.5
    rag_max_chunks_per_doc: int = 3

    # --- Agents (spec 10) ---------------------------------------------------
    agent_max_subquestions: int = 4
    agent_max_tool_calls: int = 12
    agent_timeout_sec: float = 180.0
    # fetch_url for URLs in a research request. Off unless explicitly enabled;
    # the fetch is SSRF-guarded (public addresses only, no redirects).
    agent_fetch_enabled: bool = False
    agent_fetch_max_bytes: int = 5 * 1024 * 1024
    agent_fetch_timeout_sec: float = 10.0

    # --- Ingestion ---------------------------------------------------------
    embed_batch_size: int = 64
    ingest_max_metadata_bytes: int = 8192

    # --- Chat history ------------------------------------------------------
    chat_history_pool_min_size: int = 1
    chat_history_pool_max_size: int = 10
    chat_history_pool_timeout_sec: float = 30.0

    @property
    def is_production(self) -> bool:
        return self.app_env.strip().lower() == "production"

    @property
    def reflection_enabled(self) -> bool:
        if self.grpc_reflection is not None:
            return self.grpc_reflection
        return not self.is_production


@lru_cache
def get_settings() -> Settings:
    return Settings()

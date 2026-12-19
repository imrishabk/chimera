package model

import (
	"time"

	"github.com/google/uuid"
)

type Session struct {
	ID        uuid.UUID `json:"id" db:"id"`
	UserID    uuid.UUID `json:"user_id" db:"user_id"`
	Title     string    `json:"title" db:"title"`
	CreatedAt time.Time `json:"created_at" db:"created_at"`
	UpdatedAt time.Time `json:"updated_at" db:"updated_at"`
}

// SessionUpdate is the PATCH /session/{id} body.
type SessionUpdate struct {
	Title string `json:"title" validate:"required,max=120"`
}

// SessionDocument summarises one ingested document in a session.
type SessionDocument struct {
	DocID      string `json:"doc_id"`
	Source     string `json:"source"`
	SourceType string `json:"source_type"`
	PageTitle  string `json:"page_title"`
	ChunkCount int64  `json:"chunk_count"`
}

package repo

import (
	"context"
	"errors"

	"github.com/google/uuid"
	appErrs "github.com/imrishabk/chimera/services/worker/internal/errors"
	"github.com/imrishabk/chimera/services/worker/internal/model"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type SessionRepository interface {
	CreateSession(ctx context.Context, userID uuid.UUID) (*model.Session, error)
	FetchSession(ctx context.Context, id uuid.UUID) (*model.Session, error)
	FetchSessionCount(ctx context.Context) (int, error)
	FetchSessionCountByUserID(ctx context.Context, userID uuid.UUID) (int, error)
	ListSessionByUserID(ctx context.Context, userID uuid.UUID, limit, offset int) ([]model.Session, error)
	UpdateTitle(ctx context.Context, id uuid.UUID, title string) (*model.Session, error)
	// SetTitleIfEmpty names an untitled session and bumps its activity time.
	SetTitleIfEmpty(ctx context.Context, id uuid.UUID, title string) error
	Touch(ctx context.Context, id uuid.UUID) error
	DeleteSession(ctx context.Context, id uuid.UUID) error
	// ListSessionIDsByUser returns every session ID the user owns (unpaged).
	ListSessionIDsByUser(ctx context.Context, userID uuid.UUID) ([]uuid.UUID, error)
}

const sessionColumns = "id, user_id, title, created_at, updated_at"

func scanSession(row pgx.Row) (*model.Session, error) {
	var s model.Session
	if err := row.Scan(&s.ID, &s.UserID, &s.Title, &s.CreatedAt, &s.UpdatedAt); err != nil {
		return nil, err
	}
	return &s, nil
}

type sessionRepository struct {
	pool *pgxpool.Pool
}

func NewSessionRepository(p *pgxpool.Pool) SessionRepository {
	return &sessionRepository{pool: p}
}

func (db *sessionRepository) CreateSession(ctx context.Context, userID uuid.UUID) (*model.Session, error) {
	query := `INSERT INTO sessions (user_id) VALUES ($1) RETURNING ` + sessionColumns

	s, err := scanSession(db.pool.QueryRow(ctx, query, userID))
	if err != nil {
		return nil, &appErrs.DatabaseError{Operation: "CreateSession", Err: err}
	}
	return s, nil
}

func (db *sessionRepository) FetchSession(ctx context.Context, id uuid.UUID) (*model.Session, error) {
	query := `SELECT ` + sessionColumns + ` FROM sessions WHERE id = $1`

	s, err := scanSession(db.pool.QueryRow(ctx, query, id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, appErrs.ErrSessionNotFound
		}
		return nil, &appErrs.DatabaseError{Operation: "FetchSession", Err: err}
	}
	return s, nil
}

func (db *sessionRepository) FetchSessionCount(ctx context.Context) (int, error) {
	query := `
	SELECT COUNT(*) FROM sessions
	`

	var count int
	row := db.pool.QueryRow(ctx, query)
	if err := row.Scan(&count); err != nil {
		return 0, &appErrs.DatabaseError{Operation: "FetchSessionCount", Err: err}
	}
	return count, nil
}

func (db *sessionRepository) FetchSessionCountByUserID(ctx context.Context, userID uuid.UUID) (int, error) {
	query := `
	SELECT count(*) FROM sessions WHERE user_id = $1
	`

	var count int
	row := db.pool.QueryRow(ctx, query, userID)
	if err := row.Scan(&count); err != nil {
		return 0, &appErrs.DatabaseError{Operation: "FetchSessionCountByUserID", Err: err}
	}
	return count, nil
}

// ListSessionByUserID returns the user's sessions, most recently active first.
// A user with no sessions gets an empty slice, not an error.
func (db *sessionRepository) ListSessionByUserID(ctx context.Context, userID uuid.UUID, limit, offset int) ([]model.Session, error) {
	query := `SELECT ` + sessionColumns + ` FROM sessions WHERE user_id = $1
	ORDER BY updated_at DESC, created_at DESC
	LIMIT $2 OFFSET $3`
	rows, err := db.pool.Query(ctx, query, userID, limit, offset)
	if err != nil {
		return nil, &appErrs.DatabaseError{Operation: "ListSessionByUserID", Err: err}
	}
	defer rows.Close()
	sessions := []model.Session{}
	for rows.Next() {
		s, err := scanSession(rows)
		if err != nil {
			return nil, &appErrs.DatabaseError{Operation: "ListSessionByUserID", Err: err}
		}
		sessions = append(sessions, *s)
	}
	if err := rows.Err(); err != nil {
		return nil, &appErrs.DatabaseError{Operation: "ListSessionByUserID", Err: err}
	}
	return sessions, nil
}

func (db *sessionRepository) UpdateTitle(ctx context.Context, id uuid.UUID, title string) (*model.Session, error) {
	query := `UPDATE sessions SET title = $2, updated_at = NOW() WHERE id = $1 RETURNING ` + sessionColumns
	s, err := scanSession(db.pool.QueryRow(ctx, query, id, title))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, appErrs.ErrSessionNotFound
		}
		return nil, &appErrs.DatabaseError{Operation: "UpdateTitle", Err: err}
	}
	return s, nil
}

func (db *sessionRepository) SetTitleIfEmpty(ctx context.Context, id uuid.UUID, title string) error {
	query := `UPDATE sessions
	SET title = CASE WHEN title = '' THEN $2 ELSE title END, updated_at = NOW()
	WHERE id = $1`
	if _, err := db.pool.Exec(ctx, query, id, title); err != nil {
		return &appErrs.DatabaseError{Operation: "SetTitleIfEmpty", Err: err}
	}
	return nil
}

func (db *sessionRepository) Touch(ctx context.Context, id uuid.UUID) error {
	if _, err := db.pool.Exec(ctx, `UPDATE sessions SET updated_at = NOW() WHERE id = $1`, id); err != nil {
		return &appErrs.DatabaseError{Operation: "Touch", Err: err}
	}
	return nil
}

// DeleteSession removes the session; ingest_jobs rows cascade.
func (db *sessionRepository) DeleteSession(ctx context.Context, id uuid.UUID) error {
	tag, err := db.pool.Exec(ctx, `DELETE FROM sessions WHERE id = $1`, id)
	if err != nil {
		return &appErrs.DatabaseError{Operation: "DeleteSession", Err: err}
	}
	if tag.RowsAffected() == 0 {
		return appErrs.ErrSessionNotFound
	}
	return nil
}

func (db *sessionRepository) ListSessionIDsByUser(ctx context.Context, userID uuid.UUID) ([]uuid.UUID, error) {
	rows, err := db.pool.Query(ctx, `SELECT id FROM sessions WHERE user_id = $1`, userID)
	if err != nil {
		return nil, &appErrs.DatabaseError{Operation: "ListSessionIDsByUser", Err: err}
	}
	defer rows.Close()
	ids := []uuid.UUID{}
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, &appErrs.DatabaseError{Operation: "ListSessionIDsByUser", Err: err}
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, &appErrs.DatabaseError{Operation: "ListSessionIDsByUser", Err: err}
	}
	return ids, nil
}

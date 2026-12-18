package service

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	appErrs "github.com/imrishabk/chimera/services/worker/internal/errors"
	"github.com/imrishabk/chimera/services/worker/internal/model"
)

type fakeSessionRepo struct {
	sessions map[uuid.UUID]*model.Session
	titles   map[uuid.UUID]string
	deleted  []uuid.UUID
}

func (f *fakeSessionRepo) UpdateTitle(_ context.Context, id uuid.UUID, title string) (*model.Session, error) {
	s, ok := f.sessions[id]
	if !ok {
		return nil, appErrs.ErrSessionNotFound
	}
	s.Title = title
	return s, nil
}
func (f *fakeSessionRepo) SetTitleIfEmpty(_ context.Context, id uuid.UUID, title string) error {
	if f.titles == nil {
		f.titles = map[uuid.UUID]string{}
	}
	if f.titles[id] == "" {
		f.titles[id] = title
	}
	return nil
}
func (f *fakeSessionRepo) Touch(context.Context, uuid.UUID) error { return nil }
func (f *fakeSessionRepo) ListSessionIDsByUser(_ context.Context, userID uuid.UUID) ([]uuid.UUID, error) {
	ids := []uuid.UUID{}
	for id, s := range f.sessions {
		if s.UserID == userID {
			ids = append(ids, id)
		}
	}
	return ids, nil
}
func (f *fakeSessionRepo) DeleteSession(_ context.Context, id uuid.UUID) error {
	f.deleted = append(f.deleted, id)
	delete(f.sessions, id)
	return nil
}

func (f *fakeSessionRepo) CreateSession(context.Context, uuid.UUID) (*model.Session, error) {
	return nil, errors.New("not implemented")
}
func (f *fakeSessionRepo) FetchSession(_ context.Context, id uuid.UUID) (*model.Session, error) {
	if s, ok := f.sessions[id]; ok {
		return s, nil
	}
	return nil, appErrs.ErrSessionNotFound
}
func (f *fakeSessionRepo) FetchSessionCount(context.Context) (int, error) { return 0, nil }
func (f *fakeSessionRepo) FetchSessionCountByUserID(context.Context, uuid.UUID) (int, error) {
	return 0, nil
}
func (f *fakeSessionRepo) ListSessionByUserID(context.Context, uuid.UUID, int, int) ([]model.Session, error) {
	return nil, nil
}

func TestAssertSessionOwner(t *testing.T) {
	owner := uuid.New()
	other := uuid.New()
	sid := uuid.New()
	svc := &chatService{session: &fakeSessionRepo{sessions: map[uuid.UUID]*model.Session{
		sid: {ID: sid, UserID: owner},
	}}}

	if err := svc.AssertSessionOwner(context.Background(), owner, sid); err != nil {
		t.Fatalf("owner should be allowed: %v", err)
	}
	if err := svc.AssertSessionOwner(context.Background(), other, sid); !errors.Is(err, appErrs.ErrSessionNotFound) {
		t.Fatalf("foreign user should get ErrSessionNotFound, got %v", err)
	}
	if err := svc.AssertSessionOwner(context.Background(), owner, uuid.New()); !errors.Is(err, appErrs.ErrSessionNotFound) {
		t.Fatalf("missing session should get ErrSessionNotFound, got %v", err)
	}
}

func TestGetSessionEnforcesOwnership(t *testing.T) {
	owner := uuid.New()
	other := uuid.New()
	sid := uuid.New()
	svc := &chatService{session: &fakeSessionRepo{sessions: map[uuid.UUID]*model.Session{
		sid: {ID: sid, UserID: owner},
	}}}

	if _, err := svc.GetSession(context.Background(), owner, sid); err != nil {
		t.Fatalf("owner should get session: %v", err)
	}
	if _, err := svc.GetSession(context.Background(), other, sid); !errors.Is(err, appErrs.ErrSessionNotFound) {
		t.Fatalf("foreign user should get 404 error, got %v", err)
	}
}

func TestChatAndHistoryEnforceOwnership(t *testing.T) {
	owner := uuid.New()
	other := uuid.New()
	sid := uuid.New()
	svc := &chatService{session: &fakeSessionRepo{sessions: map[uuid.UUID]*model.Session{
		sid: {ID: sid, UserID: owner},
	}}}

	req := &model.ChatRequest{SessionID: sid, Text: "hello"}
	if _, err := svc.CreateChat(context.Background(), other, req); !errors.Is(err, appErrs.ErrSessionNotFound) {
		t.Fatalf("foreign CreateChat should fail with 404, got %v", err)
	}
	if _, err := svc.ListChats(context.Background(), other, sid); !errors.Is(err, appErrs.ErrSessionNotFound) {
		t.Fatalf("foreign ListChats should fail with 404, got %v", err)
	}
}

package service

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/imrishabk/chimera/services/worker/internal/model"
)

type fakeUserSessionRepo struct {
	deletedAge time.Duration
	deleted    int64
}

func (f *fakeUserSessionRepo) FetchToken(context.Context, string) (*model.UserSession, error) {
	return nil, nil
}
func (f *fakeUserSessionRepo) RegisterToken(context.Context, string, uuid.UUID, time.Time, bool) (*model.UserSession, error) {
	return nil, nil
}
func (f *fakeUserSessionRepo) SetSessionExpiredByToken(context.Context, string) (*model.UserSession, error) {
	return nil, nil
}
func (f *fakeUserSessionRepo) SetSessionExpiredByUserID(context.Context, uuid.UUID) (*model.UserSession, error) {
	return nil, nil
}
func (f *fakeUserSessionRepo) DeleteExpiredBefore(_ context.Context, age time.Duration) (int64, error) {
	f.deletedAge = age
	return f.deleted, nil
}

func TestCleanupExpiredSessionsUsesSevenDayRetention(t *testing.T) {
	repo := &fakeUserSessionRepo{deleted: 3}
	svc := &authService{userSession: repo}
	n, err := svc.CleanupExpiredSessions(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if n != 3 {
		t.Errorf("want 3 deleted, got %d", n)
	}
	if repo.deletedAge != 7*24*time.Hour {
		t.Errorf("want 7 day retention, got %s", repo.deletedAge)
	}
}

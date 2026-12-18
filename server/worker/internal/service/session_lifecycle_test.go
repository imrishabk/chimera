package service

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	appErrs "github.com/imrishabk/chimera/services/worker/internal/errors"
	aicorepb "github.com/imrishabk/chimera/services/worker/internal/grpc"
	"github.com/imrishabk/chimera/services/worker/internal/model"
	"github.com/imrishabk/chimera/services/worker/internal/repo"
)

type fakeLifecycle struct {
	deleteErr error
	deleted   []string
}

func (f *fakeLifecycle) DeleteSessionData(_ context.Context, sid string) (*aicorepb.DeleteSessionDataResponse, error) {
	if f.deleteErr != nil {
		return nil, f.deleteErr
	}
	f.deleted = append(f.deleted, sid)
	return &aicorepb.DeleteSessionDataResponse{Success: true, VectorsDeleted: 4}, nil
}

func (f *fakeLifecycle) ListDocuments(context.Context, string) (*aicorepb.ListDocumentsResponse, error) {
	return &aicorepb.ListDocumentsResponse{Documents: []*aicorepb.DocumentSummary{
		{DocId: "d1", Source: "report.pdf", SourceType: "pdf", ChunkCount: 9},
	}}, nil
}

func lifecycleFixture() (*chatService, *fakeSessionRepo, *fakeLifecycle, uuid.UUID, uuid.UUID) {
	owner, sid := uuid.New(), uuid.New()
	repo := &fakeSessionRepo{sessions: map[uuid.UUID]*model.Session{sid: {ID: sid, UserID: owner}}}
	lc := &fakeLifecycle{}
	return &chatService{session: repo, lifecycle: lc}, repo, lc, owner, sid
}

func TestDeleteSessionCascadesThroughAICore(t *testing.T) {
	svc, repo, lc, owner, sid := lifecycleFixture()
	if err := svc.DeleteSession(context.Background(), owner, sid); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if len(lc.deleted) != 1 || lc.deleted[0] != sid.String() {
		t.Fatalf("AI Core data not deleted: %v", lc.deleted)
	}
	if len(repo.deleted) != 1 {
		t.Fatal("session row not deleted")
	}
}

func TestDeleteSessionKeepsRowWhenAICoreFails(t *testing.T) {
	svc, repo, lc, owner, sid := lifecycleFixture()
	lc.deleteErr = errors.New("unavailable")
	err := svc.DeleteSession(context.Background(), owner, sid)
	if !errors.Is(err, appErrs.ErrAICoreUnavailable) {
		t.Fatalf("want ErrAICoreUnavailable, got %v", err)
	}
	if len(repo.deleted) != 0 {
		t.Fatal("session row must survive a failed AI Core cleanup")
	}
}

func TestDeleteSessionRejectsOtherUsers(t *testing.T) {
	svc, repo, lc, _, sid := lifecycleFixture()
	err := svc.DeleteSession(context.Background(), uuid.New(), sid)
	if !errors.Is(err, appErrs.ErrSessionNotFound) {
		t.Fatalf("want ErrSessionNotFound, got %v", err)
	}
	if len(lc.deleted) != 0 || len(repo.deleted) != 0 {
		t.Fatal("nothing may be deleted for a foreign user")
	}
}

func TestListDocumentsMapsAICoreRows(t *testing.T) {
	svc, _, _, owner, sid := lifecycleFixture()
	docs, err := svc.ListDocuments(context.Background(), owner, sid)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(docs) != 1 || docs[0].Source != "report.pdf" || docs[0].ChunkCount != 9 {
		t.Fatalf("unexpected docs: %+v", docs)
	}
	if _, err := svc.ListDocuments(context.Background(), uuid.New(), sid); !errors.Is(err, appErrs.ErrSessionNotFound) {
		t.Fatalf("foreign user must not list documents, got %v", err)
	}
}

func TestRenameSessionNormalisesWhitespace(t *testing.T) {
	svc, _, _, owner, sid := lifecycleFixture()
	ses, err := svc.RenameSession(context.Background(), owner, sid, "  Quarterly   review \n")
	if err != nil {
		t.Fatalf("rename: %v", err)
	}
	if ses.Title != "Quarterly review" {
		t.Fatalf("got %q", ses.Title)
	}
	if _, err := svc.RenameSession(context.Background(), owner, sid, "   "); !errors.Is(err, appErrs.ErrEmptyTitle) {
		t.Fatalf("blank title should fail, got %v", err)
	}
}

func TestSessionTitleFrom(t *testing.T) {
	if got := SessionTitleFrom("what  is\nthis?"); got != "what is this?" {
		t.Fatalf("got %q", got)
	}
	long := SessionTitleFrom(strings.Repeat("word ", 40))
	if r := []rune(long); len(r) > 60 || !strings.HasSuffix(long, "…") {
		t.Fatalf("title not truncated: %q", long)
	}
}

type fakeUserRepo struct {
	repo.UserRepository
	deleted []uuid.UUID
}

func (f *fakeUserRepo) DeleteUser(_ context.Context, id uuid.UUID) error {
	f.deleted = append(f.deleted, id)
	return nil
}

func TestDeleteAccountCascades(t *testing.T) {
	svc, repoSessions, lc, owner, sid := lifecycleFixture()
	other := uuid.New()
	repoSessions.sessions[other] = &model.Session{ID: other, UserID: owner}
	users := &fakeUserRepo{}
	svc.user = users

	if err := svc.DeleteAccount(context.Background(), owner); err != nil {
		t.Fatalf("delete account: %v", err)
	}
	if len(lc.deleted) != 2 {
		t.Fatalf("every session's AI Core data must be deleted, got %v (first %s)", lc.deleted, sid)
	}
	if len(users.deleted) != 1 || users.deleted[0] != owner {
		t.Fatalf("user row not deleted: %v", users.deleted)
	}
}

func TestDeleteAccountAbortsOnAICoreFailure(t *testing.T) {
	svc, _, lc, owner, _ := lifecycleFixture()
	lc.deleteErr = errors.New("down")
	users := &fakeUserRepo{}
	svc.user = users

	if err := svc.DeleteAccount(context.Background(), owner); !errors.Is(err, appErrs.ErrAccountCleanup) {
		t.Fatalf("want ErrAccountCleanup, got %v", err)
	}
	if len(users.deleted) != 0 {
		t.Fatal("the user must survive a failed cleanup so it can be retried")
	}
}

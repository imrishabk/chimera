package service

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/imrishabk/chimera/services/worker/internal/config"
	appErrs "github.com/imrishabk/chimera/services/worker/internal/errors"
	aicorepb "github.com/imrishabk/chimera/services/worker/internal/grpc"
	"github.com/imrishabk/chimera/services/worker/internal/model"
)

// deletingRAG is a fakeRAG that also supports DeleteDocuments.
type deletingRAG struct {
	fakeRAG
	err     error
	deleted [][]string
}

func (d *deletingRAG) DeleteDocuments(_ context.Context, _ string, ids []string) (*aicorepb.DeleteDocumentsResponse, error) {
	if d.err != nil {
		return nil, d.err
	}
	d.deleted = append(d.deleted, ids)
	return &aicorepb.DeleteDocumentsResponse{Success: true, VectorsDeleted: int64(len(ids))}, nil
}

func seedJob(t *testing.T, repo *fakeJobRepo, owner uuid.UUID, status string, docIDs []string) uuid.UUID {
	t.Helper()
	job, _ := repo.Create(context.Background(), &model.IngestJob{SessionID: uuid.New(), UserID: owner, Status: status})
	_ = repo.SetDocIDs(context.Background(), job.ID, docIDs)
	return job.ID
}

func TestDeleteJobRemovesVectorsThenRow(t *testing.T) {
	repo, rag, owner := newFakeJobRepo(), &deletingRAG{}, uuid.New()
	svc := NewIngestJobServiceWithConfig(repo, rag, config.DefaultIngestConfig())
	id := seedJob(t, repo, owner, "completed", []string{"d1", "d2"})

	if err := svc.DeleteJob(context.Background(), owner, id); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if len(rag.deleted) != 1 || len(rag.deleted[0]) != 2 {
		t.Fatalf("vectors not deleted: %v", rag.deleted)
	}
	if _, err := repo.Get(context.Background(), id); !errors.Is(err, appErrs.ErrIngestionJobNotFound) {
		t.Fatal("job row should be gone")
	}
}

func TestDeleteJobRules(t *testing.T) {
	owner := uuid.New()
	t.Run("other user sees not found", func(t *testing.T) {
		repo, rag := newFakeJobRepo(), &deletingRAG{}
		id := seedJob(t, repo, owner, "completed", []string{"d1"})
		svc := NewIngestJobServiceWithConfig(repo, rag, config.DefaultIngestConfig())
		if err := svc.DeleteJob(context.Background(), uuid.New(), id); !errors.Is(err, appErrs.ErrIngestionJobNotFound) {
			t.Fatalf("got %v", err)
		}
		if len(rag.deleted) != 0 {
			t.Fatal("nothing may be deleted")
		}
	})
	t.Run("running job is refused", func(t *testing.T) {
		repo := newFakeJobRepo()
		id := seedJob(t, repo, owner, "processing", []string{"d1"})
		svc := NewIngestJobServiceWithConfig(repo, &deletingRAG{}, config.DefaultIngestConfig())
		if err := svc.DeleteJob(context.Background(), owner, id); !errors.Is(err, appErrs.ErrJobStillRunning) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("AI Core failure keeps the row", func(t *testing.T) {
		repo := newFakeJobRepo()
		id := seedJob(t, repo, owner, "completed", []string{"d1"})
		svc := NewIngestJobServiceWithConfig(repo, &deletingRAG{err: errors.New("down")}, config.DefaultIngestConfig())
		if err := svc.DeleteJob(context.Background(), owner, id); !errors.Is(err, appErrs.ErrAICoreUnavailable) {
			t.Fatalf("got %v", err)
		}
		if _, err := repo.Get(context.Background(), id); err != nil {
			t.Fatal("row must survive so the delete can be retried")
		}
	})
	t.Run("failed job without vectors needs no AI Core", func(t *testing.T) {
		repo := newFakeJobRepo()
		id := seedJob(t, repo, owner, "failed", nil)
		svc := NewIngestJobServiceWithConfig(repo, &fakeRAG{}, config.DefaultIngestConfig())
		if err := svc.DeleteJob(context.Background(), owner, id); err != nil {
			t.Fatalf("got %v", err)
		}
	})
}

func TestCreateJobAssignsAndRecordsDocIDs(t *testing.T) {
	repo, rag := newFakeJobRepo(), &fakeRAG{}
	svc := NewIngestJobServiceWithConfig(repo, rag, config.DefaultIngestConfig())
	job, err := svc.CreateJob(context.Background(), &model.IngestRequest{SessionID: uuid.New(), Content: "pasted text"}, uuid.New())
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if len(rag.last.Documents) != 1 {
		t.Fatalf("pasted content should become one document, got %d", len(rag.last.Documents))
	}
	docID := rag.last.Documents[0].DocID
	if _, err := uuid.Parse(docID); err != nil {
		t.Fatalf("doc_id should be a UUID, got %q", docID)
	}
	stored, _ := repo.Get(context.Background(), job.ID)
	if len(stored.DocIDs) != 1 || stored.DocIDs[0] != docID {
		t.Fatalf("job should record its doc ids, got %v", stored.DocIDs)
	}
}

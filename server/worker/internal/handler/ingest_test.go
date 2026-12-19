package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/imrishabk/chimera/server/worker/internal/config"
	appErrs "github.com/imrishabk/chimera/server/worker/internal/errors"
	aicorepb "github.com/imrishabk/chimera/server/worker/internal/grpc"
	"github.com/imrishabk/chimera/server/worker/internal/ingest"
	"github.com/imrishabk/chimera/server/worker/internal/model"
)

type mockRAG struct {
	ingest func(ctx context.Context, req *model.IngestRequest) (*aicorepb.IngestResponse, error)
	query  func(ctx context.Context, req *model.QueryRequest) (*aicorepb.QueryResponse, error)
}

func (m *mockRAG) IngestDocuments(ctx context.Context, req *model.IngestRequest) (*aicorepb.IngestResponse, error) {
	if m.ingest != nil {
		return m.ingest(ctx, req)
	}
	return &aicorepb.IngestResponse{Success: true, Count: 1}, nil
}
func (m *mockRAG) QueryRAG(ctx context.Context, req *model.QueryRequest) (*aicorepb.QueryResponse, error) {
	if m.query != nil {
		return m.query(ctx, req)
	}
	return &aicorepb.QueryResponse{Answer: "ok"}, nil
}

type mockIngestJob struct {
	createJob  func(ctx context.Context, req *model.IngestRequest, uid uuid.UUID) (*model.IngestJob, error)
	enqueue    func(ctx context.Context, sid, uid uuid.UUID, files []ingest.OpenedFile, title string) (*model.IngestJob, error)
	enqueueURL func(ctx context.Context, sid, uid uuid.UUID, urls []string, title string) (*model.IngestJob, error)
	getJob     func(ctx context.Context, id uuid.UUID) (*model.IngestJob, error)
	listJobs   func(ctx context.Context, sid uuid.UUID, limit, offset int) ([]model.IngestJob, error)
}

func (m *mockIngestJob) CreateJob(ctx context.Context, req *model.IngestRequest, uid uuid.UUID) (*model.IngestJob, error) {
	if m.createJob != nil {
		return m.createJob(ctx, req, uid)
	}
	return &model.IngestJob{ID: uuid.New(), SessionID: req.SessionID, UserID: uid, Status: "pending"}, nil
}
func (m *mockIngestJob) EnqueueUpload(ctx context.Context, sid, uid uuid.UUID, files []ingest.OpenedFile, title string) (*model.IngestJob, error) {
	if m.enqueue != nil {
		return m.enqueue(ctx, sid, uid, files, title)
	}
	return &model.IngestJob{ID: uuid.New(), SessionID: sid, UserID: uid, Status: "pending", Source: files[0].Filename}, nil
}
func (m *mockIngestJob) EnqueueURLs(ctx context.Context, sid, uid uuid.UUID, urls []string, title string) (*model.IngestJob, error) {
	if m.enqueueURL != nil {
		return m.enqueueURL(ctx, sid, uid, urls, title)
	}
	return &model.IngestJob{ID: uuid.New(), SessionID: sid, UserID: uid, Status: "pending", Source: urls[0]}, nil
}
func (m *mockIngestJob) GetJob(ctx context.Context, id uuid.UUID) (*model.IngestJob, error) {
	if m.getJob != nil {
		return m.getJob(ctx, id)
	}
	return &model.IngestJob{ID: id, UserID: testUserA}, nil
}
func (m *mockIngestJob) ListJobs(ctx context.Context, sid uuid.UUID, limit, offset int) ([]model.IngestJob, error) {
	if m.listJobs != nil {
		return m.listJobs(ctx, sid, limit, offset)
	}
	return nil, nil
}

func TestIngestPushInvalidJSON(t *testing.T) {
	h := NewIngestHandler(&mockRAG{}, &mockChatService{})
	req := authed(httptest.NewRequest(http.MethodPost, "/ingestion", strings.NewReader("{bad")), testUserA)
	w := httptest.NewRecorder()
	AppHandler(h.Push).ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("want 400 got %d", w.Code)
	}
}

func TestIngestPushValidationFail(t *testing.T) {
	h := NewIngestHandler(&mockRAG{}, &mockChatService{})
	req := authed(httptest.NewRequest(http.MethodPost, "/ingestion", strings.NewReader(`{}`)), testUserA)
	w := httptest.NewRecorder()
	AppHandler(h.Push).ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("want 400 got %d", w.Code)
	}
}

func TestIngestPushUnavailable(t *testing.T) {
	h := &IngestHandler{
		rag: &mockRAG{ingest: func(context.Context, *model.IngestRequest) (*aicorepb.IngestResponse, error) {
			return nil, context.DeadlineExceeded
		}},
		chat: &mockChatService{},
	}
	body := `{"session_id":"` + testSess.String() + `","content":"hi"}`
	req := authed(httptest.NewRequest(http.MethodPost, "/ingestion", strings.NewReader(body)), testUserA)
	w := httptest.NewRecorder()
	AppHandler(h.Push).ServeHTTP(w, req)
	if w.Code != http.StatusBadGateway {
		t.Errorf("want 502 got %d", w.Code)
	}
}

func TestIngestPushIgnoresSpoofedUserHeader(t *testing.T) {
	var got uuid.UUID
	h := NewIngestHandler(&mockRAG{}, &mockChatService{})
	h.job = &mockIngestJob{createJob: func(_ context.Context, req *model.IngestRequest, uid uuid.UUID) (*model.IngestJob, error) {
		got = uid
		return &model.IngestJob{ID: uuid.New(), SessionID: req.SessionID, UserID: uid}, nil
	}}
	body := `{"session_id":"` + testSess.String() + `","content":"hi"}`
	req := authed(httptest.NewRequest(http.MethodPost, "/ingestion", strings.NewReader(body)), testUserA)
	req.Header.Set("X-User-Id", testUserB.String())
	w := httptest.NewRecorder()
	AppHandler(h.Push).ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("want 200 got %d body %s", w.Code, w.Body.String())
	}
	if got != testUserA {
		t.Errorf("spoofed X-User-Id was trusted: want %s got %s", testUserA, got)
	}
}

func TestIngestJobGetCrossUserNotFound(t *testing.T) {
	jobID := uuid.New()
	h := NewIngestJobHandlerWithConfig(&mockIngestJob{getJob: func(_ context.Context, id uuid.UUID) (*model.IngestJob, error) {
		return &model.IngestJob{ID: id, UserID: testUserB}, nil
	}}, &mockRAG{}, &mockChatService{}, testIngestConfig())
	req := authed(httptest.NewRequest(http.MethodGet, "/ingestion/"+jobID.String(), nil), testUserA)
	req = withChiParam(req, "jobId", jobID.String())
	w := httptest.NewRecorder()
	AppHandler(h.Get).ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Fatalf("want 404 got %d body %s", w.Code, w.Body.String())
	}
}

func TestIngestJobGetOwner(t *testing.T) {
	jobID := uuid.New()
	h := NewIngestJobHandlerWithConfig(&mockIngestJob{getJob: func(_ context.Context, id uuid.UUID) (*model.IngestJob, error) {
		return &model.IngestJob{ID: id, UserID: testUserA}, nil
	}}, &mockRAG{}, &mockChatService{}, testIngestConfig())
	req := authed(httptest.NewRequest(http.MethodGet, "/ingestion/"+jobID.String(), nil), testUserA)
	req = withChiParam(req, "jobId", jobID.String())
	w := httptest.NewRecorder()
	AppHandler(h.Get).ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("want 200 got %d body %s", w.Code, w.Body.String())
	}
}

func TestIngestGetMissingJobIsNotFound(t *testing.T) {
	h := NewIngestJobHandlerWithConfig(&mockIngestJob{getJob: func(context.Context, uuid.UUID) (*model.IngestJob, error) {
		return nil, appErrs.ErrIngestionJobNotFound
	}}, &mockRAG{}, &mockChatService{}, testIngestConfig())
	req := authed(httptest.NewRequest(http.MethodGet, "/ingestion/"+uuid.NewString(), nil), testUserA)
	req = withChiParam(req, "jobId", uuid.NewString())
	w := httptest.NewRecorder()
	AppHandler(h.Get).ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Fatalf("want 404 got %d", w.Code)
	}
}

func (m *mockIngestJob) DeleteJob(_ context.Context, uid, id uuid.UUID) error {
	if uid != testUserA {
		return appErrs.ErrIngestionJobNotFound
	}
	return nil
}

func TestIngestDeleteJob(t *testing.T) {
	h := NewIngestJobHandlerWithConfig(&mockIngestJob{}, &mockRAG{}, &mockChatService{}, config.DefaultIngestConfig())
	jobID := uuid.New().String()
	cases := []struct {
		name string
		user uuid.UUID
		id   string
		want int
	}{
		{"owner", testUserA, jobID, http.StatusNoContent},
		{"other user is a no-op 204", testUserB, jobID, http.StatusNoContent},
		{"bad id", testUserA, "nope", http.StatusBadRequest},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := withChiParam(authed(httptest.NewRequest(http.MethodDelete, "/ingestion/"+tc.id, nil), tc.user), "jobId", tc.id)
			w := httptest.NewRecorder()
			AppHandler(h.Delete).ServeHTTP(w, req)
			if w.Code != tc.want {
				t.Fatalf("want %d got %d: %s", tc.want, w.Code, w.Body.String())
			}
		})
	}
}

package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/imrishabk/chimera/services/worker/internal/config"
	"github.com/imrishabk/chimera/services/worker/internal/model"
)

func foreignSessions() *mockChatService {
	return &mockChatService{owners: map[uuid.UUID]uuid.UUID{testSess: testUserB}}
}

func TestOwnershipSessionGet(t *testing.T) {
	h := NewSessionHandler(foreignSessions())
	req := authed(httptest.NewRequest(http.MethodGet, "/session/"+testSess.String(), nil), testUserA)
	req = withChiParam(req, "sessionId", testSess.String())
	w := httptest.NewRecorder()
	AppHandler(h.Get).ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Fatalf("want 404 got %d body %s", w.Code, w.Body.String())
	}
}

func TestOwnershipSessionListLegacyPath(t *testing.T) {
	h := NewSessionHandler(foreignSessions())
	req := authed(httptest.NewRequest(http.MethodGet, "/session/list/"+testUserB.String(), nil), testUserA)
	req = withChiParam(req, "userId", testUserB.String())
	w := httptest.NewRecorder()
	AppHandler(h.List).ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Fatalf("want 404 got %d body %s", w.Code, w.Body.String())
	}
	if w.Header().Get("Deprecation") == "" {
		t.Error("legacy list route should be marked deprecated")
	}
}

func TestOwnershipSessionListCanonical(t *testing.T) {
	h := NewSessionHandler(&mockChatService{listSessions: func(_ context.Context, userID uuid.UUID, _, _ int) ([]model.Session, error) {
		if userID != testUserA {
			t.Errorf("canonical list used wrong user: %s", userID)
		}
		return []model.Session{}, nil
	}})
	req := authed(httptest.NewRequest(http.MethodGet, "/session/list", nil), testUserA)
	w := httptest.NewRecorder()
	AppHandler(h.List).ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("want 200 got %d body %s", w.Code, w.Body.String())
	}
}

func TestOwnershipChatSend(t *testing.T) {
	h := NewChatHandler(foreignSessions())
	body := `{"session_id":"` + testSess.String() + `","input":"hello"}`
	req := authed(httptest.NewRequest(http.MethodPost, "/chat", strings.NewReader(body)), testUserA)
	w := httptest.NewRecorder()
	AppHandler(h.Send).ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Fatalf("want 404 got %d body %s", w.Code, w.Body.String())
	}
}

func TestOwnershipChatList(t *testing.T) {
	h := NewChatHandler(foreignSessions())
	req := authed(httptest.NewRequest(http.MethodGet, "/chat?session_id="+testSess.String(), nil), testUserA)
	w := httptest.NewRecorder()
	AppHandler(h.List).ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Fatalf("want 404 got %d body %s", w.Code, w.Body.String())
	}
}

func TestOwnershipQuery(t *testing.T) {
	h := NewQueryHandler(&mockRAG{}, foreignSessions())
	body := `{"session_id":"` + testSess.String() + `","query":"hello"}`
	req := authed(httptest.NewRequest(http.MethodPost, "/query", strings.NewReader(body)), testUserA)
	w := httptest.NewRecorder()
	AppHandler(h.Submit).ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Fatalf("want 404 got %d body %s", w.Code, w.Body.String())
	}
}

func TestOwnershipIngestPush(t *testing.T) {
	h := NewIngestHandler(&mockRAG{}, foreignSessions())
	body := `{"session_id":"` + testSess.String() + `","content":"hi"}`
	req := authed(httptest.NewRequest(http.MethodPost, "/ingestion", strings.NewReader(body)), testUserA)
	w := httptest.NewRecorder()
	AppHandler(h.Push).ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Fatalf("want 404 got %d body %s", w.Code, w.Body.String())
	}
}

func TestOwnershipIngestFetch(t *testing.T) {
	h := NewIngestJobHandlerWithConfig(&mockIngestJob{}, &mockRAG{}, foreignSessions(), config.DefaultIngestConfig())
	body := `{"session_id":"` + testSess.String() + `","urls":["https://example.com/a"]}`
	req := authed(httptest.NewRequest(http.MethodPost, "/ingestion/fetch", strings.NewReader(body)), testUserA)
	w := httptest.NewRecorder()
	AppHandler(h.FetchURLs).ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Fatalf("want 404 got %d body %s", w.Code, w.Body.String())
	}
}

func TestOwnershipIngestUpload(t *testing.T) {
	h := NewIngestJobHandlerWithConfig(&mockIngestJob{}, &mockRAG{}, foreignSessions(), config.DefaultIngestConfig())
	req := multipartUpload(t, testSess.String(), map[string][]byte{"notes.txt": []byte("hello world from upload test content")})
	w := httptest.NewRecorder()
	AppHandler(h.Upload).ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Fatalf("want 404 got %d body %s", w.Code, w.Body.String())
	}
}

func TestOwnershipIngestList(t *testing.T) {
	h := NewIngestJobHandlerWithConfig(&mockIngestJob{}, &mockRAG{}, foreignSessions(), config.DefaultIngestConfig())
	req := authed(httptest.NewRequest(http.MethodGet, "/ingestion/list/"+testSess.String(), nil), testUserA)
	req = withChiParam(req, "sessionId", testSess.String())
	w := httptest.NewRecorder()
	AppHandler(h.List).ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Fatalf("want 404 got %d body %s", w.Code, w.Body.String())
	}
}

func TestOwnershipOwnerCanCompute(t *testing.T) {
	owners := &mockChatService{owners: map[uuid.UUID]uuid.UUID{testSess: testUserA}}
	// Query owner -> 200.
	q := NewQueryHandler(&mockRAG{}, owners)
	qbody := `{"session_id":"` + testSess.String() + `","query":"hello"}`
	qreq := authed(httptest.NewRequest(http.MethodPost, "/query", strings.NewReader(qbody)), testUserA)
	qw := httptest.NewRecorder()
	AppHandler(q.Submit).ServeHTTP(qw, qreq)
	if qw.Code != http.StatusOK {
		t.Fatalf("query owner want 200 got %d", qw.Code)
	}

	// Chat owner -> 200.
	c := NewChatHandler(owners)
	cbody := `{"session_id":"` + testSess.String() + `","input":"hello"}`
	creq := authed(httptest.NewRequest(http.MethodPost, "/chat", strings.NewReader(cbody)), testUserA)
	cw := httptest.NewRecorder()
	AppHandler(c.Send).ServeHTTP(cw, creq)
	if cw.Code != http.StatusOK {
		t.Fatalf("chat owner want 200 got %d", cw.Code)
	}

	// Ingest owner -> 200.
	i := NewIngestHandler(&mockRAG{}, owners)
	ibody := `{"session_id":"` + testSess.String() + `","content":"hi"}`
	ireq := authed(httptest.NewRequest(http.MethodPost, "/ingestion", strings.NewReader(ibody)), testUserA)
	iw := httptest.NewRecorder()
	AppHandler(i.Push).ServeHTTP(iw, ireq)
	if iw.Code != http.StatusOK {
		t.Fatalf("ingest owner want 200 got %d", iw.Code)
	}
}

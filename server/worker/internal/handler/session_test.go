package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/imrishabk/chimera/server/worker/internal/auth"
	appErrs "github.com/imrishabk/chimera/server/worker/internal/errors"
	aicorepb "github.com/imrishabk/chimera/server/worker/internal/grpc"
	"github.com/imrishabk/chimera/server/worker/internal/model"
)

var (
	testUserA = uuid.MustParse("11111111-1111-1111-1111-111111111111")
	testUserB = uuid.MustParse("22222222-2222-2222-2222-222222222222")
	testSess  = uuid.MustParse("33333333-3333-3333-3333-333333333333")
)

// authed attaches the authenticated identity exactly as the auth middleware
// does. Handler tests must never rely on X-User-Id or body user_id.
func authed(req *http.Request, uid uuid.UUID) *http.Request {
	return req.WithContext(auth.WithSession(req.Context(), &model.UserSession{UserID: uid}))
}

type mockChatService struct {
	owners             map[uuid.UUID]uuid.UUID
	createSession      func(ctx context.Context, userID uuid.UUID) (*model.Session, error)
	getSession         func(ctx context.Context, userID, id uuid.UUID) (*model.Session, error)
	listSessions       func(ctx context.Context, userID uuid.UUID, limit, offset int) ([]model.Session, error)
	assertSessionOwner func(ctx context.Context, userID, sessionID uuid.UUID) error
	createChat         func(ctx context.Context, userID uuid.UUID, req *model.ChatRequest) (*aicorepb.ChatResponse, error)
	chatStream         func(ctx context.Context, userID uuid.UUID, req *model.ChatRequest) (aicorepb.AIService_ChatStreamClient, error)
	listChats          func(ctx context.Context, userID, sid uuid.UUID) ([]*aicorepb.Message, error)
}

func (m *mockChatService) CreateSession(ctx context.Context, userID uuid.UUID) (*model.Session, error) {
	if m.createSession != nil {
		return m.createSession(ctx, userID)
	}
	return &model.Session{ID: uuid.New(), UserID: userID}, nil
}

func (m *mockChatService) AssertSessionOwner(ctx context.Context, userID, sessionID uuid.UUID) error {
	if m.assertSessionOwner != nil {
		return m.assertSessionOwner(ctx, userID, sessionID)
	}
	if m.owners != nil {
		if owner, ok := m.owners[sessionID]; !ok || owner != userID {
			return appErrs.ErrSessionNotFound
		}
	}
	return nil
}

func (m *mockChatService) GetSession(ctx context.Context, userID, id uuid.UUID) (*model.Session, error) {
	if m.getSession != nil {
		return m.getSession(ctx, userID, id)
	}
	if err := m.AssertSessionOwner(ctx, userID, id); err != nil {
		return nil, err
	}
	return &model.Session{ID: id, UserID: userID}, nil
}

func (m *mockChatService) ListSessions(ctx context.Context, userID uuid.UUID, limit, offset int) ([]model.Session, error) {
	if m.listSessions != nil {
		return m.listSessions(ctx, userID, limit, offset)
	}
	return []model.Session{}, nil
}

func (m *mockChatService) CreateChat(ctx context.Context, userID uuid.UUID, req *model.ChatRequest) (*aicorepb.ChatResponse, error) {
	if m.createChat != nil {
		return m.createChat(ctx, userID, req)
	}
	if err := m.AssertSessionOwner(ctx, userID, req.SessionID); err != nil {
		return nil, err
	}
	return &aicorepb.ChatResponse{SessionId: req.SessionID.String()}, nil
}

func (m *mockChatService) ChatStream(ctx context.Context, userID uuid.UUID, req *model.ChatRequest) (aicorepb.AIService_ChatStreamClient, error) {
	if m.chatStream != nil {
		return m.chatStream(ctx, userID, req)
	}
	if err := m.AssertSessionOwner(ctx, userID, req.SessionID); err != nil {
		return nil, err
	}
	return nil, nil
}

func (m *mockChatService) ListChats(ctx context.Context, userID, sid uuid.UUID) ([]*aicorepb.Message, error) {
	if m.listChats != nil {
		return m.listChats(ctx, userID, sid)
	}
	if err := m.AssertSessionOwner(ctx, userID, sid); err != nil {
		return nil, err
	}
	return []*aicorepb.Message{}, nil
}

func TestSessionCreateInvalidJSON(t *testing.T) {
	h := NewSessionHandler(&mockChatService{})
	req := authed(httptest.NewRequest(http.MethodPost, "/session", strings.NewReader("{invalid")), testUserA)
	w := httptest.NewRecorder()
	AppHandler(h.Create).ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("want 400 got %d", w.Code)
	}
}

func TestSessionCreateUsesContextUserNotBody(t *testing.T) {
	var got uuid.UUID
	h := NewSessionHandler(&mockChatService{
		createSession: func(_ context.Context, userID uuid.UUID) (*model.Session, error) {
			got = userID
			return &model.Session{ID: uuid.New(), UserID: userID}, nil
		},
	})
	body := `{"user_id":"` + testUserB.String() + `"}`
	req := authed(httptest.NewRequest(http.MethodPost, "/session", strings.NewReader(body)), testUserA)
	w := httptest.NewRecorder()
	AppHandler(h.Create).ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("want 200 got %d body %s", w.Code, w.Body.String())
	}
	if got != testUserA {
		t.Errorf("body user_id influenced ownership: want %s got %s", testUserA, got)
	}
}

func TestSessionCreateWithoutAuthIsUnauthorized(t *testing.T) {
	h := NewSessionHandler(&mockChatService{})
	req := httptest.NewRequest(http.MethodPost, "/session", strings.NewReader(`{}`))
	w := httptest.NewRecorder()
	AppHandler(h.Create).ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Errorf("want 401 got %d", w.Code)
	}
}

func TestSessionGetInvalidID(t *testing.T) {
	h := NewSessionHandler(&mockChatService{})
	req := authed(httptest.NewRequest(http.MethodGet, "/session/invalid", nil), testUserA)
	w := httptest.NewRecorder()
	AppHandler(h.Get).ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("want 400 got %d", w.Code)
	}
}

func TestSessionCreateBodyTooLarge(t *testing.T) {
	h := NewSessionHandler(&mockChatService{})
	body := `{"user_id":"` + strings.Repeat("x", 2048) + `"}`
	req := authed(httptest.NewRequest(http.MethodPost, "/session", strings.NewReader(body)), testUserA)
	req.Body = http.MaxBytesReader(httptest.NewRecorder(), req.Body, 16)
	w := httptest.NewRecorder()
	AppHandler(h.Create).ServeHTTP(w, req)
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("want 413 got %d", w.Code)
	}
}

func (m *mockChatService) RenameSession(ctx context.Context, userID, sid uuid.UUID, title string) (*model.Session, error) {
	if err := m.AssertSessionOwner(ctx, userID, sid); err != nil {
		return nil, err
	}
	return &model.Session{ID: sid, UserID: userID, Title: title}, nil
}

func (m *mockChatService) DeleteSession(ctx context.Context, userID, sid uuid.UUID) error {
	return m.AssertSessionOwner(ctx, userID, sid)
}

func (m *mockChatService) ListDocuments(ctx context.Context, userID, sid uuid.UUID) ([]model.SessionDocument, error) {
	if err := m.AssertSessionOwner(ctx, userID, sid); err != nil {
		return nil, err
	}
	return []model.SessionDocument{{DocID: "d1", Source: "a.md", ChunkCount: 2}}, nil
}

func TestSessionLifecycleHandlersEnforceOwnership(t *testing.T) {
	sid := uuid.New()
	svc := &mockChatService{owners: map[uuid.UUID]uuid.UUID{sid: testUserA}}
	h := NewSessionHandler(svc)

	cases := []struct {
		name    string
		method  string
		handler func(http.ResponseWriter, *http.Request) error
		body    string
		user    uuid.UUID
		want    int
	}{
		{"rename own", http.MethodPatch, h.Update, `{"title":"New name"}`, testUserA, http.StatusOK},
		{"rename foreign", http.MethodPatch, h.Update, `{"title":"x"}`, testUserB, http.StatusNotFound},
		{"rename empty", http.MethodPatch, h.Update, `{"title":""}`, testUserA, http.StatusBadRequest},
		{"delete own", http.MethodDelete, h.Delete, ``, testUserA, http.StatusNoContent},
		{"delete foreign is a no-op 204", http.MethodDelete, h.Delete, ``, testUserB, http.StatusNoContent},
		{"docs own", http.MethodGet, h.Documents, ``, testUserA, http.StatusOK},
		{"docs foreign", http.MethodGet, h.Documents, ``, testUserB, http.StatusNotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, "/session/"+sid.String(), strings.NewReader(tc.body))
			req = withChiParam(authed(req, tc.user), "sessionId", sid.String())
			w := httptest.NewRecorder()
			AppHandler(tc.handler).ServeHTTP(w, req)
			if w.Code != tc.want {
				t.Fatalf("want %d got %d: %s", tc.want, w.Code, w.Body.String())
			}
		})
	}
}

func (m *mockChatService) DeleteAccount(context.Context, uuid.UUID) error { return nil }

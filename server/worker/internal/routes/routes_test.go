package routes

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	aicorepb "github.com/imrishabk/chimera/server/worker/internal/grpc"
	"github.com/imrishabk/chimera/server/worker/internal/handler"
	"github.com/imrishabk/chimera/server/worker/internal/model"
	"github.com/imrishabk/chimera/server/worker/internal/service"
)

func setupRouter() http.Handler {
	svc := &service.Services{}
	h := handler.NewHandlers(svc)
	return Configure(svc, h)
}

func TestHealthRoute(t *testing.T) {
	r := setupRouter()
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d", w.Code)
	}
	t.Log("Health route responds with 200")
}

func TestAuthRegisterRouteExists(t *testing.T) {
	r := setupRouter()
	req := httptest.NewRequest(http.MethodPost, "/auth/register", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code == http.StatusNotFound {
		t.Errorf("auth register route should exist, got 404")
	}
	t.Logf("Auth register responds with status %d", w.Code)
}

var (
	routeUserA = uuid.MustParse("aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa")
	routeUserB = uuid.MustParse("bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb")
)

type routeAuthService struct{}

func (routeAuthService) LoginUser(context.Context, *model.LoginRequest) (string, error) {
	return "t", nil
}
func (routeAuthService) RegisterUser(context.Context, *model.RegisterRequest) (*model.User, error) {
	return &model.User{ID: routeUserA}, nil
}
func (routeAuthService) GetUser(_ context.Context, id uuid.UUID) (*model.User, error) {
	return &model.User{ID: id, Username: "alice"}, nil
}
func (routeAuthService) UpdateUser(_ context.Context, id uuid.UUID, _ *model.UpdateUserRequest) (*model.User, error) {
	return &model.User{ID: id}, nil
}
func (routeAuthService) RefreshUserSession(context.Context, string, time.Time) (string, error) {
	return "t2", nil
}
func (routeAuthService) Logout(context.Context, string) error { return nil }
func (routeAuthService) LogoutFromAllDevice(context.Context, uuid.UUID) error {
	return nil
}
func (routeAuthService) LogoutFromAllDeviceByToken(context.Context, string) error { return nil }
func (routeAuthService) ValidateToken(context.Context, string) (*model.UserSession, error) {
	return &model.UserSession{UserID: routeUserA}, nil
}
func (routeAuthService) CleanupExpiredSessions(context.Context) (int64, error) { return 0, nil }

type routeChatService struct{}

func (routeChatService) CreateSession(_ context.Context, uid uuid.UUID) (*model.Session, error) {
	return &model.Session{ID: uuid.New(), UserID: uid}, nil
}
func (routeChatService) GetSession(_ context.Context, uid, sid uuid.UUID) (*model.Session, error) {
	return &model.Session{ID: sid, UserID: uid}, nil
}
func (routeChatService) ListSessions(context.Context, uuid.UUID, int, int) ([]model.Session, error) {
	return []model.Session{}, nil
}
func (routeChatService) AssertSessionOwner(context.Context, uuid.UUID, uuid.UUID) error {
	return nil
}
func (routeChatService) CreateChat(context.Context, uuid.UUID, *model.ChatRequest) (*aicorepb.ChatResponse, error) {
	return &aicorepb.ChatResponse{}, nil
}
func (routeChatService) ChatStream(context.Context, uuid.UUID, *model.ChatRequest) (aicorepb.AIService_ChatStreamClient, error) {
	return nil, nil
}
func (routeChatService) ListChats(context.Context, uuid.UUID, uuid.UUID) ([]*aicorepb.Message, error) {
	return nil, nil
}

func authenticatedRouter() http.Handler {
	svc := &service.Services{Auth: routeAuthService{}, Chat: routeChatService{}}
	return Configure(svc, handler.NewHandlers(svc))
}

func TestSessionListCanonicalRoute(t *testing.T) {
	r := authenticatedRouter()
	req := httptest.NewRequest(http.MethodGet, "/session/list", nil)
	req.Header.Set("Authorization", "Bearer token")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("want 200 got %d body %s", w.Code, w.Body.String())
	}
}

func TestSessionListLegacyRouteRejectsOtherUser(t *testing.T) {
	r := authenticatedRouter()
	req := httptest.NewRequest(http.MethodGet, "/session/list/"+routeUserB.String(), nil)
	req.Header.Set("Authorization", "Bearer token")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Fatalf("want 404 got %d body %s", w.Code, w.Body.String())
	}
}

func TestAuthMeRoute(t *testing.T) {
	r := authenticatedRouter()
	req := httptest.NewRequest(http.MethodGet, "/auth/me", nil)
	req.Header.Set("Authorization", "Bearer token")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("want 200 got %d body %s", w.Code, w.Body.String())
	}
}

func TestProtectedRouteRequiresToken(t *testing.T) {
	r := authenticatedRouter()
	req := httptest.NewRequest(http.MethodGet, "/session/list", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("want 401 got %d", w.Code)
	}
}

func (routeChatService) RenameSession(_ context.Context, uid, sid uuid.UUID, title string) (*model.Session, error) {
	return &model.Session{ID: sid, UserID: uid, Title: title}, nil
}
func (routeChatService) DeleteSession(context.Context, uuid.UUID, uuid.UUID) error { return nil }
func (routeChatService) ListDocuments(context.Context, uuid.UUID, uuid.UUID) ([]model.SessionDocument, error) {
	return []model.SessionDocument{}, nil
}

func (routeAuthService) VerifyPassword(context.Context, uuid.UUID, string) error { return nil }
func (routeChatService) DeleteAccount(context.Context, uuid.UUID) error          { return nil }

func TestCollectionRoutesIgnoreTrailingSlash(t *testing.T) {
	r := authenticatedRouter()
	for _, path := range []string{"/session", "/session/", "/session/list", "/session/list/"} {
		method := http.MethodPost
		if strings.Contains(path, "list") {
			method = http.MethodGet
		}
		req := httptest.NewRequest(method, path, nil)
		req.Header.Set("Authorization", "Bearer token")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Errorf("%s %s: want 200 got %d", method, path, w.Code)
		}
	}
}

func TestListResponsesCarryPaginationMeta(t *testing.T) {
	r := authenticatedRouter()
	req := httptest.NewRequest(http.MethodGet, "/session/list?limit=5&offset=10", nil)
	req.Header.Set("Authorization", "Bearer token")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if !strings.Contains(w.Body.String(), `"meta":{"limit":5,"offset":10,"has_more":false}`) {
		t.Fatalf("missing meta: %s", w.Body.String())
	}
	bad := httptest.NewRequest(http.MethodGet, "/session/list?limit=abc", nil)
	bad.Header.Set("Authorization", "Bearer token")
	w = httptest.NewRecorder()
	r.ServeHTTP(w, bad)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("non-numeric limit should be 400, got %d", w.Code)
	}
}

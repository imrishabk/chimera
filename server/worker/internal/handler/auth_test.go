package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	appErrs "github.com/imrishabk/chimera/services/worker/internal/errors"
	"github.com/imrishabk/chimera/services/worker/internal/model"
)

type mockAuthService struct {
	getUser    func(ctx context.Context, id uuid.UUID) (*model.User, error)
	updateUser func(ctx context.Context, id uuid.UUID, req *model.UpdateUserRequest) (*model.User, error)
}

func (m *mockAuthService) LoginUser(context.Context, *model.LoginRequest) (string, error) {
	return "token", nil
}
func (m *mockAuthService) RegisterUser(context.Context, *model.RegisterRequest) (*model.User, error) {
	return &model.User{ID: testUserA}, nil
}
func (m *mockAuthService) GetUser(ctx context.Context, id uuid.UUID) (*model.User, error) {
	if m.getUser != nil {
		return m.getUser(ctx, id)
	}
	return &model.User{ID: id, Username: "user"}, nil
}
func (m *mockAuthService) UpdateUser(ctx context.Context, id uuid.UUID, req *model.UpdateUserRequest) (*model.User, error) {
	if m.updateUser != nil {
		return m.updateUser(ctx, id, req)
	}
	return &model.User{ID: id}, nil
}
func (m *mockAuthService) RefreshUserSession(context.Context, string, time.Time) (string, error) {
	return "new-token", nil
}
func (m *mockAuthService) Logout(context.Context, string) error { return nil }
func (m *mockAuthService) LogoutFromAllDevice(context.Context, uuid.UUID) error {
	return nil
}
func (m *mockAuthService) LogoutFromAllDeviceByToken(context.Context, string) error {
	return nil
}
func (m *mockAuthService) ValidateToken(context.Context, string) (*model.UserSession, error) {
	return &model.UserSession{UserID: testUserA}, nil
}
func (m *mockAuthService) CleanupExpiredSessions(context.Context) (int64, error) {
	return 0, nil
}

func TestMeReturnsContextUser(t *testing.T) {
	var got uuid.UUID
	h := NewAuthHandler(&mockAuthService{getUser: func(_ context.Context, id uuid.UUID) (*model.User, error) {
		got = id
		return &model.User{ID: id, Username: "alice"}, nil
	}})
	req := authed(httptest.NewRequest(http.MethodGet, "/auth/me", nil), testUserA)
	w := httptest.NewRecorder()
	AppHandler(h.Me).ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("want 200 got %d", w.Code)
	}
	if got != testUserA {
		t.Errorf("Me used wrong identity: want %s got %s", testUserA, got)
	}
	if !strings.Contains(w.Body.String(), `"id":"`+testUserA.String()+`"`) {
		t.Errorf("response missing user id: %s", w.Body.String())
	}
}

func TestMeRequiresAuth(t *testing.T) {
	h := NewAuthHandler(&mockAuthService{})
	req := httptest.NewRequest(http.MethodGet, "/auth/me", nil)
	w := httptest.NewRecorder()
	AppHandler(h.Me).ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Errorf("want 401 got %d", w.Code)
	}
}

func TestUpdateUserCrossUserForbidden(t *testing.T) {
	called := false
	h := NewAuthHandler(&mockAuthService{updateUser: func(context.Context, uuid.UUID, *model.UpdateUserRequest) (*model.User, error) {
		called = true
		return &model.User{}, nil
	}})
	body := `{"old_password":"OldPassw0rd!","new_password":"NewPassw0rd!"}`
	req := authed(httptest.NewRequest(http.MethodPut, "/auth/", strings.NewReader(body)), testUserA)
	req = withChiParam(req, "userId", testUserB.String())
	w := httptest.NewRecorder()
	AppHandler(h.UpdateUser).ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatalf("want 403 got %d body %s", w.Code, w.Body.String())
	}
	if called {
		t.Error("service must not be called for another user's account")
	}
}

func TestUpdateUserOwnerAllowed(t *testing.T) {
	h := NewAuthHandler(&mockAuthService{})
	body := `{"old_password":"OldPassw0rd!","new_password":"NewPassw0rd!"}`
	req := authed(httptest.NewRequest(http.MethodPut, "/auth/", strings.NewReader(body)), testUserA)
	req = withChiParam(req, "userId", testUserA.String())
	w := httptest.NewRecorder()
	AppHandler(h.UpdateUser).ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("want 200 got %d body %s", w.Code, w.Body.String())
	}
}

func TestLoginBodyTooLarge(t *testing.T) {
	h := NewAuthHandler(&mockAuthService{})
	body := `{"username":"` + strings.Repeat("a", 2048) + `","password":"x"}`
	req := httptest.NewRequest(http.MethodPost, "/auth/login", strings.NewReader(body))
	req.Body = http.MaxBytesReader(httptest.NewRecorder(), req.Body, 64)
	w := httptest.NewRecorder()
	AppHandler(h.Login).ServeHTTP(w, req)
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("want 413 got %d body %s", w.Code, w.Body.String())
	}
}

func TestLoginInvalidJSONIsBadRequest(t *testing.T) {
	h := NewAuthHandler(&mockAuthService{})
	req := httptest.NewRequest(http.MethodPost, "/auth/login", strings.NewReader("{bad"))
	w := httptest.NewRecorder()
	AppHandler(h.Login).ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("want 400 got %d", w.Code)
	}
}

func (m *mockAuthService) VerifyPassword(_ context.Context, _ uuid.UUID, password string) error {
	if password != "Correct#1" {
		return appErrs.ErrIncorrectPassword
	}
	return nil
}

type recordingAccounts struct{ deleted []uuid.UUID }

func (r *recordingAccounts) DeleteAccount(_ context.Context, id uuid.UUID) error {
	r.deleted = append(r.deleted, id)
	return nil
}

func TestDeleteUser(t *testing.T) {
	cases := []struct {
		name   string
		caller uuid.UUID
		target uuid.UUID
		body   string
		want   int
	}{
		{"self with password", testUserA, testUserA, `{"password":"Correct#1"}`, http.StatusNoContent},
		{"wrong password", testUserA, testUserA, `{"password":"nope"}`, http.StatusUnauthorized},
		{"missing password", testUserA, testUserA, `{}`, http.StatusBadRequest},
		{"someone else", testUserA, testUserB, `{"password":"Correct#1"}`, http.StatusForbidden},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			accounts := &recordingAccounts{}
			h := NewAuthHandler(&mockAuthService{}, accounts)
			req := httptest.NewRequest(http.MethodDelete, "/auth/"+tc.target.String(), strings.NewReader(tc.body))
			req = withChiParam(authed(req, tc.caller), "userId", tc.target.String())
			w := httptest.NewRecorder()
			AppHandler(h.DeleteUser).ServeHTTP(w, req)
			if w.Code != tc.want {
				t.Fatalf("want %d got %d: %s", tc.want, w.Code, w.Body.String())
			}
			if (tc.want == http.StatusNoContent) != (len(accounts.deleted) == 1) {
				t.Fatalf("deleted=%v for status %d", accounts.deleted, w.Code)
			}
		})
	}
}

func TestUpdateProfileWithoutPasswordFields(t *testing.T) {
	h := NewAuthHandler(&mockAuthService{})
	body := `{"username":"new_name","email":"new@example.com"}`
	req := httptest.NewRequest(http.MethodPut, "/auth/"+testUserA.String(), strings.NewReader(body))
	req = withChiParam(authed(req, testUserA), "userId", testUserA.String())
	w := httptest.NewRecorder()
	AppHandler(h.UpdateUser).ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("profile-only update must not need password fields, got %d: %s", w.Code, w.Body.String())
	}
}

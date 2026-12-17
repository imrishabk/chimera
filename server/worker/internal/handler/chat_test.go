package handler

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestChatSendInvalidJSON(t *testing.T) {
	h := NewChatHandler(&mockChatService{})
	req := authed(httptest.NewRequest(http.MethodPost, "/chat", strings.NewReader("{bad")), testUserA)
	w := httptest.NewRecorder()
	AppHandler(h.Send).ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("want 400 got %d", w.Code)
	}
}

func TestChatSendValidationFail(t *testing.T) {
	h := NewChatHandler(&mockChatService{})
	req := authed(httptest.NewRequest(http.MethodPost, "/chat", strings.NewReader(`{"input":""}`)), testUserA)
	w := httptest.NewRecorder()
	AppHandler(h.Send).ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("want 400 for missing session_id, got %d", w.Code)
	}
}

func TestChatListInvalidSession(t *testing.T) {
	h := NewChatHandler(&mockChatService{})
	req := authed(httptest.NewRequest(http.MethodGet, "/chat?session_id=bad", nil), testUserA)
	w := httptest.NewRecorder()
	AppHandler(h.List).ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("want 400 got %d", w.Code)
	}
}

func TestChatListRequiresAuth(t *testing.T) {
	h := NewChatHandler(&mockChatService{})
	req := httptest.NewRequest(http.MethodGet, "/chat?session_id="+testSess.String(), nil)
	w := httptest.NewRecorder()
	AppHandler(h.List).ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Errorf("want 401 got %d", w.Code)
	}
}

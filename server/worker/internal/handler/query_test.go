package handler

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestQuerySubmitInvalidJSON(t *testing.T) {
	h := NewQueryHandler(&mockRAG{}, &mockChatService{})
	req := authed(httptest.NewRequest(http.MethodPost, "/query", strings.NewReader("{bad")), testUserA)
	w := httptest.NewRecorder()
	AppHandler(h.Submit).ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("want 400 got %d", w.Code)
	}
}

func TestQuerySubmitValidationFail(t *testing.T) {
	h := NewQueryHandler(&mockRAG{}, &mockChatService{})
	req := authed(httptest.NewRequest(http.MethodPost, "/query", strings.NewReader(`{"query":""}`)), testUserA)
	w := httptest.NewRecorder()
	AppHandler(h.Submit).ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("want 400 got %d", w.Code)
	}
}

func TestQueryRequiresAuth(t *testing.T) {
	h := NewQueryHandler(&mockRAG{}, &mockChatService{})
	body := `{"session_id":"` + testSess.String() + `","query":"hello"}`
	req := httptest.NewRequest(http.MethodPost, "/query", strings.NewReader(body))
	w := httptest.NewRecorder()
	AppHandler(h.Submit).ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Errorf("want 401 got %d", w.Code)
	}
}

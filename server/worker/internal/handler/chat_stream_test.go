package handler

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	aicorepb "github.com/imrishabk/chimera/services/worker/internal/grpc"
	"github.com/imrishabk/chimera/services/worker/internal/model"
)

// fakeChatStream replays frames, then returns err (io.EOF by default).
type fakeChatStream struct {
	grpc.ClientStream
	frames []*aicorepb.ChatResponse
	err    error
}

func (f *fakeChatStream) Recv() (*aicorepb.ChatResponse, error) {
	if len(f.frames) == 0 {
		if f.err != nil {
			return nil, f.err
		}
		return nil, io.EOF
	}
	frame := f.frames[0]
	f.frames = f.frames[1:]
	return frame, nil
}

func streamRequest(t *testing.T, stream *fakeChatStream) (string, *model.ChatRequest) {
	t.Helper()
	var got *model.ChatRequest
	svc := &mockChatService{
		chatStream: func(_ context.Context, _ uuid.UUID, req *model.ChatRequest) (aicorepb.AIService_ChatStreamClient, error) {
			got = req
			return stream, nil
		},
	}
	sid := uuid.New()
	body := `{"session_id":"` + sid.String() + `","input":"hi"}`
	req := authed(httptest.NewRequest(http.MethodPost, "/chat/stream", strings.NewReader(body)), testUserA)
	w := httptest.NewRecorder()
	AppHandler(NewChatHandler(svc).Stream).ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("want 200 got %d: %s", w.Code, w.Body.String())
	}
	if ct := w.Header().Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("unexpected content type %q", ct)
	}
	return w.Body.String(), got
}

func TestChatStreamEmitsMetaTokensAndDone(t *testing.T) {
	stream := &fakeChatStream{frames: []*aicorepb.ChatResponse{
		{Message: &aicorepb.Message{Role: "assistant"}, Sources: []*aicorepb.Source{
			{Content: "evidence", Metadata: map[string]string{"source": "a.md"}, Score: 0.9},
		}},
		{Message: &aicorepb.Message{Role: "assistant", Content: "Hello [Source 1]"}},
		{Message: &aicorepb.Message{Role: "assistant"}, Done: true},
	}}
	body, req := streamRequest(t, stream)

	if !req.UseRAG() {
		t.Fatal("RAG should default to on")
	}
	meta := strings.Index(body, "event: meta\n")
	token := strings.Index(body, `"token":"Hello [Source 1]"`)
	done := strings.Index(body, "event: done\n")
	if meta < 0 || token < 0 || done < 0 || !(meta < token && token < done) {
		t.Fatalf("frames out of order or missing:\n%s", body)
	}
	if !strings.Contains(body, `"content":"evidence"`) {
		t.Fatalf("meta frame missing sources:\n%s", body)
	}
	if strings.Count(body, "event: meta") != 1 || strings.Count(body, "event: done") != 1 {
		t.Fatalf("meta and done must be sent exactly once:\n%s", body)
	}
}

func TestChatStreamSendsMetaEvenWithoutSources(t *testing.T) {
	stream := &fakeChatStream{frames: []*aicorepb.ChatResponse{
		{Message: &aicorepb.Message{Content: "plain"}},
	}}
	body, _ := streamRequest(t, stream)
	if !strings.HasPrefix(body, "event: meta\ndata: {") || !strings.Contains(body, `"sources":[]`) {
		t.Fatalf("expected leading empty meta frame:\n%s", body)
	}
	if !strings.Contains(body, "event: done") {
		t.Fatalf("EOF must produce a done event:\n%s", body)
	}
}

func TestChatStreamForwardsWarning(t *testing.T) {
	stream := &fakeChatStream{frames: []*aicorepb.ChatResponse{
		{Warning: "search unavailable"},
	}}
	body, _ := streamRequest(t, stream)
	if !strings.Contains(body, "event: warning\ndata: {\"warning\":\"search unavailable\"}") {
		t.Fatalf("missing warning frame:\n%s", body)
	}
}

func TestChatStreamErrorIsSanitised(t *testing.T) {
	stream := &fakeChatStream{err: status.Error(codes.Unavailable, "dial tcp 10.0.0.5:50051: secret detail")}
	body, _ := streamRequest(t, stream)
	if !strings.Contains(body, "event: error") {
		t.Fatalf("missing error event:\n%s", body)
	}
	if strings.Contains(body, "10.0.0.5") {
		t.Fatalf("internal error detail leaked:\n%s", body)
	}
}

func TestChatRequestRAGOptOut(t *testing.T) {
	off := false
	if (&model.ChatRequest{RAG: &off}).UseRAG() {
		t.Fatal("rag:false must disable grounding")
	}
}

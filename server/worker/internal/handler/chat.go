package handler

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-playground/validator/v10"
	"github.com/google/uuid"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	appErrs "github.com/imrishabk/chimera/server/worker/internal/errors"
	aicorepb "github.com/imrishabk/chimera/server/worker/internal/grpc"
	"github.com/imrishabk/chimera/server/worker/internal/metrics"
	"github.com/imrishabk/chimera/server/worker/internal/model"
	"github.com/imrishabk/chimera/server/worker/internal/service"
	appValidator "github.com/imrishabk/chimera/server/worker/internal/validator"
)

type ChatHandler struct {
	svc service.ChatService
}

func NewChatHandler(svc service.ChatService) *ChatHandler {
	return &ChatHandler{svc: svc}
}

func (h *ChatHandler) Send(w http.ResponseWriter, r *http.Request) error {
	userID, ok := currentUserID(r)
	if !ok {
		return appErrs.ErrInvalidToken
	}
	var req model.ChatRequest
	if err := decodeJSON(r, &req); err != nil {
		return err
	}
	if err := appValidator.Validate.Struct(req); err != nil {
		var valErrs validator.ValidationErrors
		if errors.As(err, &valErrs) {
			return &appErrs.ValidationError{Fields: valErrs}
		}
		return err
	}
	resp, err := h.svc.CreateChat(r.Context(), userID, &req)
	if err != nil {
		return err
	}
	return writeJSONData(w, http.StatusOK, resp)
}

func (h *ChatHandler) List(w http.ResponseWriter, r *http.Request) error {
	userID, ok := currentUserID(r)
	if !ok {
		return appErrs.ErrInvalidToken
	}
	sessionIDStr := r.URL.Query().Get("session_id")
	if sessionIDStr == "" {
		sessionIDStr = chi.URLParam(r, "sessionId")
	}
	sid, err := uuid.Parse(sessionIDStr)
	if err != nil {
		return appErrs.ErrInvalidSession
	}
	messages, err := h.svc.ListChats(r.Context(), userID, sid)
	if err != nil {
		return err
	}
	return writeJSONData(w, http.StatusOK, messages)
}

func (h *ChatHandler) Stream(w http.ResponseWriter, r *http.Request) error {
	userID, ok := currentUserID(r)
	if !ok {
		return appErrs.ErrInvalidToken
	}
	var req model.ChatRequest
	if err := decodeJSON(r, &req); err != nil {
		return err
	}
	if err := appValidator.Validate.Struct(req); err != nil {
		var valErrs validator.ValidationErrors
		if errors.As(err, &valErrs) {
			return &appErrs.ValidationError{Fields: valErrs}
		}
		return err
	}

	stream, err := h.svc.ChatStream(r.Context(), userID, &req)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	metrics.ChatStreamsActive.Inc()
	defer metrics.ChatStreamsActive.Dec()

	sse := newSSEWriter(w)
	sessionID := req.SessionID.String()
	metaSent := false
	sendMeta := func(sources []*aicorepb.Source) {
		if metaSent {
			return
		}
		metaSent = true
		sse.event("meta", map[string]interface{}{
			"session_id": sessionID,
			"sources":    sseSources(sources),
		})
	}

	ctx := r.Context()
	for {
		if ctx.Err() != nil {
			return nil
		}

		resp, err := stream.Recv()
		if err == io.EOF {
			sendMeta(nil)
			sse.event("done", map[string]interface{}{"done": true, "session_id": sessionID})
			return nil
		}
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			sendMeta(nil)
			sse.event("error", map[string]string{"error": streamErrorMessage(err)})
			return nil
		}

		sendMeta(resp.GetSources())
		if warning := resp.GetWarning(); warning != "" {
			sse.event("warning", map[string]string{"warning": warning})
		}

		content := resp.GetMessage().GetContent()
		if content != "" {
			role := resp.GetMessage().GetRole()
			if role == "" {
				role = "assistant"
			}
			sse.event("", map[string]interface{}{
				"token":      content,
				"content":    content,
				"role":       role,
				"done":       false,
				"session_id": sessionID,
			})
		}
		if resp.GetDone() {
			sse.event("done", map[string]interface{}{"done": true, "session_id": sessionID})
			// AI Core ends the stream right after done; reading the EOF
			// completes the RPC cleanly (and lets the client record it).
			_, _ = stream.Recv()
			return nil
		}
	}
}

// sseWriter writes Server-Sent Events frames and flushes after each one.
type sseWriter struct {
	w       http.ResponseWriter
	flusher http.Flusher
}

func (s *sseWriter) flush() {
	if s.flusher != nil {
		s.flusher.Flush()
	}
}

func newSSEWriter(w http.ResponseWriter) *sseWriter {
	flusher, _ := w.(http.Flusher)
	return &sseWriter{w: w, flusher: flusher}
}

// event writes one frame. An empty name produces a default "message" frame.
func (s *sseWriter) event(name string, payload interface{}) {
	data, err := json.Marshal(payload)
	if err != nil {
		return
	}
	if name != "" {
		_, _ = fmt.Fprintf(s.w, "event: %s\n", name)
	}
	_, _ = fmt.Fprintf(s.w, "data: %s\n\n", data)
	if s.flusher != nil {
		s.flusher.Flush()
	}
}

type sseSource struct {
	Content  string            `json:"content"`
	Metadata map[string]string `json:"metadata"`
	Score    float32           `json:"score"`
}

func sseSources(sources []*aicorepb.Source) []sseSource {
	out := make([]sseSource, 0, len(sources))
	for _, source := range sources {
		metadata := source.GetMetadata()
		if metadata == nil {
			metadata = map[string]string{}
		}
		out = append(out, sseSource{
			Content:  source.GetContent(),
			Metadata: metadata,
			Score:    source.GetScore(),
		})
	}
	return out
}

// streamErrorMessage turns a gRPC failure into a message safe to show users.
func streamErrorMessage(err error) string {
	st, ok := status.FromError(err)
	if !ok {
		return "The answer stream failed. Try sending the question again."
	}
	switch st.Code() {
	case codes.ResourceExhausted:
		return "The model provider is rate limiting requests. Wait a moment and try again."
	case codes.Unavailable, codes.DeadlineExceeded:
		return "The model provider is unavailable right now. Try again shortly."
	case codes.InvalidArgument:
		if msg := st.Message(); msg != "" {
			return msg
		}
		return "The question could not be processed."
	default:
		return "The answer stream failed. Try sending the question again."
	}
}

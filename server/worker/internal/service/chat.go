package service

import (
	"context"
	"fmt"
	"os"
	"strings"

	"charm.land/log/v2"

	"github.com/google/uuid"

	appErrs "github.com/imrishabk/chimera/services/worker/internal/errors"
	aicorepb "github.com/imrishabk/chimera/services/worker/internal/grpc"
	grpcclient "github.com/imrishabk/chimera/services/worker/internal/grpc/client"
	"github.com/imrishabk/chimera/services/worker/internal/model"
	"github.com/imrishabk/chimera/services/worker/internal/repo"
)

// ChatService owns sessions, their chat history and the session-scoped access
// rules. Every method that touches an existing session takes the caller's
// user ID and enforces ownership before doing any work.
type ChatService interface {
	CreateSession(c context.Context, userID uuid.UUID) (*model.Session, error)
	GetSession(c context.Context, userID, sessionID uuid.UUID) (*model.Session, error)
	ListSessions(c context.Context, userID uuid.UUID, limit, offset int) ([]model.Session, error)
	// AssertSessionOwner returns ErrSessionNotFound when the session does not
	// exist or belongs to another user. It never reveals which case applies.
	AssertSessionOwner(c context.Context, userID, sessionID uuid.UUID) error
	CreateChat(c context.Context, userID uuid.UUID, r *model.ChatRequest) (*aicorepb.ChatResponse, error)
	ChatStream(c context.Context, userID uuid.UUID, r *model.ChatRequest) (aicorepb.AIService_ChatStreamClient, error)
	ListChats(c context.Context, userID, sessionID uuid.UUID) ([]*aicorepb.Message, error)
	RenameSession(c context.Context, userID, sessionID uuid.UUID, title string) (*model.Session, error)
	// DeleteSession removes AI Core data first; the session row is kept when
	// that fails so the delete can be retried without orphaning vectors.
	DeleteSession(c context.Context, userID, sessionID uuid.UUID) error
	ListDocuments(c context.Context, userID, sessionID uuid.UUID) ([]model.SessionDocument, error)
	// DeleteAccount removes all of a user's AI Core data, then the user row
	// (which cascades sessions, jobs and tokens). Nothing is deleted from the
	// worker database unless every AI Core cleanup succeeded.
	DeleteAccount(c context.Context, userID uuid.UUID) error
}

// sessionLifecycleClient is the slice of the AI Core client lifecycle needs.
type sessionLifecycleClient interface {
	DeleteSessionData(ctx context.Context, sessionID string) (*aicorepb.DeleteSessionDataResponse, error)
	ListDocuments(ctx context.Context, sessionID string) (*aicorepb.ListDocumentsResponse, error)
}

type chatService struct {
	user       repo.UserRepository
	session    repo.SessionRepository
	grpcClient *grpcclient.Client
	// lifecycle defaults to grpcClient; tests substitute a fake.
	lifecycle sessionLifecycleClient
}

func NewChatService(userRepo repo.UserRepository, sessionRepo repo.SessionRepository) ChatService {
	grpcAddr := os.Getenv("GRPC_AI_HOST")
	if grpcAddr == "" {
		grpcAddr = "localhost:50051"
	}
	client, err := grpcclient.NewClient(grpcAddr)
	if err != nil {
		// If Python AI Core is not running, log but don't crash.
		// The service will fall back to stub responses.
		client = nil
		_ = err // suppressed for startup resilience
	}
	svc := &chatService{
		user:       userRepo,
		session:    sessionRepo,
		grpcClient: client,
	}
	if client != nil {
		svc.lifecycle = client
	}
	return svc
}

func (s *chatService) CreateSession(c context.Context, userID uuid.UUID) (*model.Session, error) {
	if userID == uuid.Nil {
		return nil, appErrs.ErrInvalidUser
	}
	return s.session.CreateSession(c, userID)
}

// AssertSessionOwner loads the session and compares its owner. A missing row and
// a foreign owner both produce ErrSessionNotFound so callers cannot enumerate
// other users' session IDs.
func (s *chatService) AssertSessionOwner(c context.Context, userID, sessionID uuid.UUID) error {
	if userID == uuid.Nil || sessionID == uuid.Nil {
		return appErrs.ErrSessionNotFound
	}
	ses, err := s.session.FetchSession(c, sessionID)
	if err != nil {
		return appErrs.ErrSessionNotFound
	}
	if ses.UserID != userID {
		return appErrs.ErrSessionNotFound
	}
	return nil
}

func (s *chatService) GetSession(c context.Context, userID, sessionID uuid.UUID) (*model.Session, error) {
	if err := s.AssertSessionOwner(c, userID, sessionID); err != nil {
		return nil, err
	}
	return s.session.FetchSession(c, sessionID)
}

func (s *chatService) ListSessions(c context.Context, userID uuid.UUID, limit, offset int) ([]model.Session, error) {
	if userID == uuid.Nil {
		return nil, appErrs.ErrInvalidUser
	}
	return s.session.ListSessionByUserID(c, userID, limit, offset)
}

func (s *chatService) ListChats(c context.Context, userID, sessionID uuid.UUID) ([]*aicorepb.Message, error) {
	if err := s.AssertSessionOwner(c, userID, sessionID); err != nil {
		return nil, err
	}
	// History lives in AI Core (PostgresChatMessageHistory), fetched over gRPC.
	if s.grpcClient == nil {
		return []*aicorepb.Message{}, nil
	}
	resp, err := s.grpcClient.GetChatHistory(c, sessionID.String())
	if err != nil {
		return nil, fmt.Errorf("AI Core GetChatHistory call failed: %w", err)
	}
	if resp == nil {
		return []*aicorepb.Message{}, nil
	}
	return resp.GetMessages(), nil
}

func (s *chatService) CreateChat(c context.Context, userID uuid.UUID, r *model.ChatRequest) (*aicorepb.ChatResponse, error) {
	if r == nil || r.SessionID == uuid.Nil {
		return nil, fmt.Errorf("chat request or session_id is required")
	}
	if err := s.AssertSessionOwner(c, userID, r.SessionID); err != nil {
		return nil, err
	}

	if s.grpcClient == nil {
		return &aicorepb.ChatResponse{
			SessionId: r.SessionID.String(),
			Message: &aicorepb.Message{
				Role:    "assistant",
				Content: "AI Core unavailable — gRPC client not connected to Python service at localhost:50051",
			},
			Done: true,
		}, nil
	}

	s.noteActivity(c, r)

	// Convert model.ChatRequest to gRPC proto messages
	protoMessages := []*aicorepb.Message{
		{
			Role:    "user",
			Content: r.Text,
		},
	}

	resp, err := s.grpcClient.Chat(c, r.SessionID.String(), protoMessages, chatOptions(r))
	if err != nil {
		return nil, fmt.Errorf("AI Core Chat call failed: %w", err)
	}

	return resp, nil
}

func (s *chatService) ChatStream(c context.Context, userID uuid.UUID, r *model.ChatRequest) (aicorepb.AIService_ChatStreamClient, error) {
	if r == nil || r.SessionID == uuid.Nil {
		return nil, fmt.Errorf("chat request or session_id is required")
	}
	if err := s.AssertSessionOwner(c, userID, r.SessionID); err != nil {
		return nil, err
	}
	if s.grpcClient == nil {
		return nil, fmt.Errorf("AI Core unavailable — gRPC client not connected")
	}
	s.noteActivity(c, r)
	protoMessages := []*aicorepb.Message{
		{
			Role:    "user",
			Content: r.Text,
		},
	}
	stream, err := s.grpcClient.ChatStream(c, r.SessionID.String(), protoMessages, chatOptions(r))
	if err != nil {
		return nil, fmt.Errorf("AI Core ChatStream call failed: %w", err)
	}
	return stream, nil
}

// chatOptions resolves grounding defaults: RAG is on unless the caller opts out.
func chatOptions(r *model.ChatRequest) grpcclient.ChatOptions {
	return grpcclient.ChatOptions{
		Temperature: 0.7,
		UseRAG:      r.UseRAG(),
		RAGK:        r.K,
		Filter:      r.Filter,
	}
}

// noteActivity names an untitled session after its first question and moves it
// to the top of the rail. Failures are logged, never surfaced to the user.
func (s *chatService) noteActivity(c context.Context, r *model.ChatRequest) {
	if err := s.session.SetTitleIfEmpty(c, r.SessionID, SessionTitleFrom(r.Text)); err != nil {
		log.Warn("chat: session title update failed", "session_id", r.SessionID.String(), "error", err)
	}
}

// SessionTitleFrom derives a single-line title of at most 60 runes.
func SessionTitleFrom(text string) string {
	title := strings.Join(strings.Fields(text), " ")
	runes := []rune(title)
	if len(runes) > 60 {
		title = strings.TrimSpace(string(runes[:59])) + "…"
	}
	return title
}

func (s *chatService) RenameSession(c context.Context, userID, sessionID uuid.UUID, title string) (*model.Session, error) {
	if err := s.AssertSessionOwner(c, userID, sessionID); err != nil {
		return nil, err
	}
	title = strings.Join(strings.Fields(title), " ")
	if title == "" {
		return nil, appErrs.ErrEmptyTitle
	}
	return s.session.UpdateTitle(c, sessionID, title)
}

func (s *chatService) DeleteSession(c context.Context, userID, sessionID uuid.UUID) error {
	if err := s.AssertSessionOwner(c, userID, sessionID); err != nil {
		return err
	}
	if s.lifecycle == nil {
		return appErrs.ErrAICoreUnavailable
	}
	resp, err := s.lifecycle.DeleteSessionData(c, sessionID.String())
	if err != nil || (resp != nil && !resp.GetSuccess()) {
		log.Warn("session delete: AI Core cleanup failed", "session_id", sessionID.String(), "error", err)
		return appErrs.ErrAICoreUnavailable
	}
	log.Info("session delete: AI Core data removed",
		"session_id", sessionID.String(),
		"vectors", resp.GetVectorsDeleted(),
		"messages", resp.GetMessagesDeleted())
	return s.session.DeleteSession(c, sessionID)
}

func (s *chatService) ListDocuments(c context.Context, userID, sessionID uuid.UUID) ([]model.SessionDocument, error) {
	if err := s.AssertSessionOwner(c, userID, sessionID); err != nil {
		return nil, err
	}
	if s.lifecycle == nil {
		return []model.SessionDocument{}, nil
	}
	resp, err := s.lifecycle.ListDocuments(c, sessionID.String())
	if err != nil {
		return nil, appErrs.ErrAICoreUnavailable
	}
	docs := make([]model.SessionDocument, 0, len(resp.GetDocuments()))
	for _, d := range resp.GetDocuments() {
		docs = append(docs, model.SessionDocument{
			DocID:      d.GetDocId(),
			Source:     d.GetSource(),
			SourceType: d.GetSourceType(),
			PageTitle:  d.GetPageTitle(),
			ChunkCount: d.GetChunkCount(),
		})
	}
	return docs, nil
}

func (s *chatService) DeleteAccount(c context.Context, userID uuid.UUID) error {
	if userID == uuid.Nil {
		return appErrs.ErrInvalidUser
	}
	ids, err := s.session.ListSessionIDsByUser(c, userID)
	if err != nil {
		return err
	}
	if len(ids) > 0 && s.lifecycle == nil {
		return appErrs.ErrAICoreUnavailable
	}
	failures := 0
	for _, sid := range ids {
		resp, err := s.lifecycle.DeleteSessionData(c, sid.String())
		if err != nil || (resp != nil && !resp.GetSuccess()) {
			failures++
			log.Warn("account delete: session cleanup failed", "session_id", sid.String(), "error", err)
		}
	}
	if failures > 0 {
		log.Warn("account delete: aborted", "user_id", userID.String(), "failed_sessions", failures, "sessions", len(ids))
		return appErrs.ErrAccountCleanup
	}
	if err := s.user.DeleteUser(c, userID); err != nil {
		return err
	}
	log.Info("account delete: completed", "user_id", userID.String(), "sessions", len(ids))
	return nil
}

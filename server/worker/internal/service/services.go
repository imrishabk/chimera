package service

import (
	"context"
	"time"

	"github.com/imrishabk/chimera/services/worker/internal/repo"
)

type Services struct {
	Auth      AuthService
	Chat      ChatService
	RAG       RAGService
	IngestJob IngestJobService
}

func NewServices(repos *repo.Repositories) *Services {
	s := &Services{
		Auth: NewAuthService(repos.User, repos.UserSession),
		Chat: NewChatService(repos.User, repos.Session),
	}
	// Expired sessions are pruned at startup and hourly. The goroutine lives
	// for the process lifetime; production shutdown terminates the process.
	go RunSessionCleanup(context.Background(), s.Auth, time.Hour)
	return s
}

func NewServicesWithRAG(repos *repo.Repositories, rag RAGService) *Services {
	s := NewServices(repos)
	s.RAG = rag
	s.IngestJob = NewIngestJobService(repos.IngestJob, rag)
	return s
}

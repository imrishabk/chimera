package auth

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/imrishabk/chimera/services/worker/internal/model"
)

func TestWithSessionRoundTrip(t *testing.T) {
	uid := uuid.New()
	ctx := WithSession(context.Background(), &model.UserSession{UserID: uid})
	ses, ok := FromContext(ctx)
	if !ok || ses.UserID != uid {
		t.Fatalf("session not stored: ok=%v ses=%+v", ok, ses)
	}
	if got, ok := UserID(ctx); !ok || got != uid {
		t.Fatalf("UserID = %s, %v", got, ok)
	}
	if got, ok := MustUserID(ctx); !ok || got != uid {
		t.Fatalf("MustUserID = %s, %v", got, ok)
	}
}

func TestFromContextMissingOrNil(t *testing.T) {
	if _, ok := FromContext(context.Background()); ok {
		t.Fatal("empty context should not carry a session")
	}
	if _, ok := UserID(context.Background()); ok {
		t.Fatal("empty context should not carry a user id")
	}
	ctx := WithSession(context.Background(), &model.UserSession{UserID: uuid.Nil})
	if _, ok := UserID(ctx); ok {
		t.Fatal("nil user id should not be usable")
	}
}

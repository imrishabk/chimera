package service

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	appErrs "github.com/imrishabk/chimera/services/worker/internal/errors"
	"github.com/imrishabk/chimera/services/worker/internal/model"
	"github.com/imrishabk/chimera/services/worker/internal/repo"
	"github.com/imrishabk/chimera/services/worker/internal/util"
)

type loginUserRepo struct {
	repo.UserRepository
	user *model.User
	err  error
}

func (f *loginUserRepo) FetchUserByUsername(context.Context, string) (*model.User, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.user, nil
}

func TestLoginFailuresAreUnauthorizedAndIdentical(t *testing.T) {
	hash, err := util.HashPassword("Right#pass1")
	if err != nil {
		t.Fatal(err)
	}
	known := &loginUserRepo{user: &model.User{ID: uuid.New(), PasswordHash: hash}}
	unknown := &loginUserRepo{err: appErrs.ErrUserNotFound}

	_, wrongPassword := (&authService{user: known}).LoginUser(context.Background(), &model.LoginRequest{Username: "ada", Password: "nope"})
	_, noSuchUser := (&authService{user: unknown}).LoginUser(context.Background(), &model.LoginRequest{Username: "ghost", Password: "nope"})

	for name, err := range map[string]error{"wrong password": wrongPassword, "unknown user": noSuchUser} {
		if !errors.Is(err, appErrs.ErrInvalidCredentials) {
			t.Errorf("%s: want ErrInvalidCredentials (401), got %v", name, err)
		}
	}
}

func TestLoginDatabaseErrorIsNotReportedAsBadCredentials(t *testing.T) {
	dbErr := &appErrs.DatabaseError{Operation: "FetchUserByUsername", Err: errors.New("conn refused")}
	_, err := (&authService{user: &loginUserRepo{err: dbErr}}).LoginUser(context.Background(), &model.LoginRequest{Username: "ada", Password: "x"})
	if errors.Is(err, appErrs.ErrInvalidCredentials) {
		t.Fatal("an outage must not look like a wrong password")
	}
}

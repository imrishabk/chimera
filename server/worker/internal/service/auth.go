package service

import (
	"context"
	"errors"
	"sync"
	"time"

	"charm.land/log/v2"
	"github.com/google/uuid"
	appErrs "github.com/imrishabk/chimera/services/worker/internal/errors"
	"github.com/imrishabk/chimera/services/worker/internal/model"
	"github.com/imrishabk/chimera/services/worker/internal/repo"
	"github.com/imrishabk/chimera/services/worker/internal/util"
)

type AuthService interface {
	LoginUser(c context.Context, r *model.LoginRequest) (string, error)
	RegisterUser(c context.Context, r *model.RegisterRequest) (*model.User, error)
	GetUser(c context.Context, userID uuid.UUID) (*model.User, error)
	UpdateUser(c context.Context, userID uuid.UUID, r *model.UpdateUserRequest) (*model.User, error)
	RefreshUserSession(c context.Context, token string, expiresAt time.Time) (string, error)
	Logout(c context.Context, token string) error
	LogoutFromAllDevice(c context.Context, userID uuid.UUID) error
	LogoutFromAllDeviceByToken(c context.Context, token string) error
	ValidateToken(c context.Context, token string) (*model.UserSession, error)
	// CleanupExpiredSessions deletes sessions that expired more than the
	// retention window (currently 7 days) ago. It is safe to call concurrently.
	CleanupExpiredSessions(c context.Context) (int64, error)
	// VerifyPassword re-checks the caller's password before destructive actions.
	VerifyPassword(c context.Context, userID uuid.UUID, password string) error
}

// expiredSessionCleaner is implemented by the Postgres user-session
// repository. Keeping it as a narrow optional interface avoids widening the
// repository interface for every consumer.
type expiredSessionCleaner interface {
	DeleteExpiredBefore(ctx context.Context, age time.Duration) (int64, error)
}

type authService struct {
	user        repo.UserRepository
	userSession repo.UserSessionRepository
}

func NewAuthService(userRepo repo.UserRepository, sessionRepo repo.UserSessionRepository) AuthService {
	return &authService{user: userRepo, userSession: sessionRepo}
}

func (s *authService) LoginUser(c context.Context, r *model.LoginRequest) (string, error) {
	u, err := s.user.FetchUserByUsername(c, r.Username)
	if err != nil {
		if !errors.Is(err, appErrs.ErrUserNotFound) {
			return "", err // database trouble is a 500, not a bad login
		}
		// Spend the same bcrypt time as a real check so response timing does
		// not reveal which usernames exist.
		util.VerifyPassword(r.Password, dummyPasswordHash())
		return "", appErrs.ErrInvalidCredentials
	}
	if !util.VerifyPassword(r.Password, u.PasswordHash) {
		return "", appErrs.ErrInvalidCredentials
	}
	token, err := util.CreateUserSession()
	if err != nil {
		return "", err
	}
	expiresAt := time.Now().Add(24 * time.Hour)
	if _, err := s.userSession.RegisterToken(c, token, u.ID, expiresAt, false); err != nil {
		return "", err
	}
	return token, nil
}

func (s *authService) RegisterUser(c context.Context, r *model.RegisterRequest) (*model.User, error) {
	passwordHash, err := util.HashPassword(r.Password)
	if err != nil {
		return nil, err
	}
	u, err := s.user.CreateUser(c, r.Username, r.Email, passwordHash)
	if err != nil {
		return nil, err
	}
	return u, nil
}

func (s *authService) GetUser(c context.Context, userID uuid.UUID) (*model.User, error) {
	u, err := s.user.FetchUser(c, userID)
	if err != nil {
		return nil, err
	}
	return u, nil
}

func (s *authService) UpdateUser(c context.Context, userID uuid.UUID, r *model.UpdateUserRequest) (*model.User, error) {
	u, err := s.user.FetchUser(c, userID)
	if err != nil {
		return nil, err
	}
	// The current password is required to set a new one. Username and email
	// changes are allowed for the authenticated owner without it.
	if r.NewPassword != "" && !util.VerifyPassword(r.OldPassword, u.PasswordHash) {
		return nil, appErrs.ErrIncorrectPassword
	}
	var passwordHash string
	if r.NewPassword != "" {
		passwordHash, err = util.HashPassword(r.NewPassword)
	} else {
		passwordHash = ""
	}
	if err != nil {
		return nil, err
	}
	u, err = s.user.UpdateUser(c, userID, r.Username, r.Email, passwordHash)
	if err != nil {
		return nil, err
	}
	return u, nil
}

func (s *authService) RefreshUserSession(c context.Context, token string, expiresAt time.Time) (string, error) {
	ses, err := s.userSession.FetchToken(c, token)
	if err != nil {
		return "", appErrs.ErrInvalidToken
	}
	if ses.Expired || time.Now().After(ses.ExpiresAt) {
		return "", appErrs.ErrExpiredToken
	}
	if _, err := s.userSession.SetSessionExpiredByToken(c, token); err != nil {
		return "", err
	}
	if expiresAt.IsZero() || expiresAt.Before(time.Now()) {
		expiresAt = time.Now().Add(24 * time.Hour)
	}
	t, err := util.CreateUserSession()
	if err != nil {
		return "", err
	}
	if _, err := s.userSession.RegisterToken(c, t, ses.UserID, expiresAt, false); err != nil {
		return "", err
	}
	return t, nil
}

func (s *authService) Logout(c context.Context, token string) error {
	if token == "" {
		return appErrs.ErrInvalidToken
	}
	_, err := s.userSession.SetSessionExpiredByToken(c, token)
	return err
}

func (s *authService) LogoutFromAllDevice(c context.Context, userID uuid.UUID) error {
	if userID == uuid.Nil {
		return appErrs.ErrInvalidUser
	}
	_, err := s.userSession.SetSessionExpiredByUserID(c, userID)
	return err
}

func (s *authService) LogoutFromAllDeviceByToken(c context.Context, token string) error {
	if token == "" {
		return appErrs.ErrInvalidToken
	}
	ses, err := s.userSession.FetchToken(c, token)
	if err != nil {
		return appErrs.ErrInvalidToken
	}
	// Allow logout even if already expired - still deactivate all for idempotency
	_, err = s.userSession.SetSessionExpiredByUserID(c, ses.UserID)
	return err
}

func (s *authService) ValidateToken(c context.Context, token string) (*model.UserSession, error) {
	if token == "" {
		return nil, appErrs.ErrInvalidToken
	}
	ses, err := s.userSession.FetchToken(c, token)
	if err != nil {
		return nil, appErrs.ErrInvalidToken
	}
	if ses.Expired {
		return nil, appErrs.ErrExpiredToken
	}
	if time.Now().After(ses.ExpiresAt) {
		return nil, appErrs.ErrExpiredToken
	}
	return ses, nil
}

// CleanupExpiredSessions removes sessions that expired more than seven days
// ago. Repositories without cleanup support (e.g. lightweight test doubles)
// are treated as a no-op.
func (s *authService) CleanupExpiredSessions(c context.Context) (int64, error) {
	cleaner, ok := s.userSession.(expiredSessionCleaner)
	if !ok {
		return 0, nil
	}
	return cleaner.DeleteExpiredBefore(c, 7*24*time.Hour)
}

// RunSessionCleanup runs CleanupExpiredSessions once at startup and then on
// every interval until ctx is cancelled. Callers typically pass time.Hour.
func RunSessionCleanup(ctx context.Context, svc AuthService, interval time.Duration) {
	if interval <= 0 {
		interval = time.Hour
	}
	run := func() {
		n, err := svc.CleanupExpiredSessions(ctx)
		if err != nil {
			log.Warn("auth: expired session cleanup failed", "error", err)
			return
		}
		if n > 0 {
			log.Info("auth: removed expired sessions", "count", n)
		}
	}
	run()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			run()
		}
	}
}

func (s *authService) VerifyPassword(c context.Context, userID uuid.UUID, password string) error {
	u, err := s.user.FetchUser(c, userID)
	if err != nil {
		return err
	}
	if !util.VerifyPassword(password, u.PasswordHash) {
		return appErrs.ErrIncorrectPassword
	}
	return nil
}

var (
	dummyHashOnce sync.Once
	dummyHash     string
)

// dummyPasswordHash is a bcrypt hash of a random value, computed once, used
// to equalise login timing for unknown usernames.
func dummyPasswordHash() string {
	dummyHashOnce.Do(func() {
		h, err := util.HashPassword(uuid.NewString())
		if err == nil {
			dummyHash = h
		}
	})
	return dummyHash
}

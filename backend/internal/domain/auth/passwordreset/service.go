// Package passwordreset implements the forgot / reset password flow: a
// one-time, hashed, expiring token mailed as a link to the frontend.
package passwordreset

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/antti/home-warehouse/go-backend/internal/domain/auth/session"
	"github.com/antti/home-warehouse/go-backend/internal/domain/auth/user"
	"github.com/antti/home-warehouse/go-backend/internal/shared"
)

// TokenTTL is how long a reset link stays valid.
const TokenTTL = time.Hour

var (
	// ErrInvalidToken covers unknown, used and expired tokens alike.
	ErrInvalidToken = errors.New("invalid or expired reset token")
	// ErrPasswordLength: 8 is the app minimum, 72 bytes is bcrypt's cap.
	ErrPasswordLength = errors.New("password must be 8 to 72 bytes")
)

// TokenStore persists reset tokens. Only hashes are stored.
type TokenStore interface {
	Create(ctx context.Context, userID uuid.UUID, tokenHash string, expiresAt time.Time) error
	// Consume marks a live token used and returns its user, or ErrInvalidToken.
	Consume(ctx context.Context, tokenHash string) (uuid.UUID, error)
}

// Users is the slice of user.Repository the flow needs.
type Users interface {
	FindByEmail(ctx context.Context, email string) (*user.User, error)
	FindByID(ctx context.Context, id uuid.UUID) (*user.User, error)
	Save(ctx context.Context, u *user.User) error
}

// Sessions revokes every session of a user after a reset.
type Sessions interface {
	RevokeAll(ctx context.Context, userID uuid.UUID) error
}

// Mailer sends a plain-text email.
type Mailer interface {
	Send(ctx context.Context, to, subject, body string) error
}

// Service runs the reset flow.
type Service struct {
	tokens   TokenStore
	users    Users
	sessions Sessions
	mailer   Mailer
	appURL   string
}

// NewService creates a Service. appURL is the frontend base URL for the link.
func NewService(tokens TokenStore, users Users, sessions Sessions, mailer Mailer, appURL string) *Service {
	return &Service{tokens: tokens, users: users, sessions: sessions, mailer: mailer, appURL: strings.TrimRight(appURL, "/")}
}

// RequestReset mails a reset link if email belongs to an active user. An
// unknown or inactive email is not an error: the caller answers the same way
// either way so the endpoint doesn't confirm which emails exist.
func (s *Service) RequestReset(ctx context.Context, email string) error {
	u, err := s.users.FindByEmail(ctx, email)
	if errors.Is(err, shared.ErrNotFound) || (err == nil && (u == nil || !u.IsActive())) {
		return nil
	}
	if err != nil {
		return err
	}

	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return err
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	if err := s.tokens.Create(ctx, u.ID(), session.HashToken(token), time.Now().Add(TokenTTL)); err != nil {
		return err
	}

	link := s.appURL + "/reset-password?token=" + token
	body := fmt.Sprintf("Someone asked to reset the password for your Home Warehouse account.\n\n"+
		"Open this link within an hour to choose a new password:\n%s\n\n"+
		"If it wasn't you, ignore this email; your password stays the same.\n", link)
	return s.mailer.Send(ctx, u.Email(), "Reset your Home Warehouse password", body)
}

// Reset sets a new password from a valid token, burns the token and signs
// the user out everywhere. The password is checked before Consume: a password
// rejected after it would burn the link.
func (s *Service) Reset(ctx context.Context, token, newPassword string) error {
	if n := len(newPassword); n < 8 || n > 72 {
		return ErrPasswordLength
	}
	userID, err := s.tokens.Consume(ctx, session.HashToken(token))
	if err != nil {
		return err
	}
	u, err := s.users.FindByID(ctx, userID)
	if errors.Is(err, shared.ErrNotFound) || (err == nil && u == nil) {
		return ErrInvalidToken
	}
	if err != nil {
		return err
	}
	if err := u.UpdatePassword(newPassword); err != nil {
		return err
	}
	if err := s.users.Save(ctx, u); err != nil {
		return err
	}
	return s.sessions.RevokeAll(ctx, userID)
}

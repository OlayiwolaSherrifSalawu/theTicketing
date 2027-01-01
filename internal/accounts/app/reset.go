package app

import (
	"context"
	"errors"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	accounts "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/accounts/domain"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
)

const (
	resetWindow  = time.Hour
	maxResets    = 3  // emails one account can be sent per window
	maxAllResets = 40 // emails to everyone per window, to protect the daily quota
	sendTimeout  = 20 * time.Second
)

// Mailer sends a plain-text email.
type Mailer interface {
	Send(ctx context.Context, to, subject, text string) error
}

// CanReset reports whether the site can email password reset links.
func (s *Service) CanReset() bool { return s.Mail != nil }

// RequestReset emails a reset link if the address has an account. The caller
// isn't told whether it does, and the email goes out in the background, so
// the time taken doesn't tell either.
func (s *Service) RequestReset(ctx context.Context, email string) error {
	u, err := s.Users.ByEmail(ctx, strings.TrimSpace(email))
	if errors.Is(err, accounts.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if u.PasswordHash == accounts.LockedPassword || !s.resets.allow(u.ID, time.Now()) {
		return nil
	}
	token, err := s.Tokens.IssueReset(u)
	if err != nil {
		return err
	}
	link := strings.TrimRight(s.SiteURL, "/") + "/reset-password?" + url.Values{"token": {token}}.Encode()
	text := "Hello " + u.UserName + ",\n\n" +
		"Someone asked to reset the password for your theTicketing account. To choose a new one, open this link within an hour:\n\n" +
		link + "\n\n" +
		"The link works once. If you didn't ask for this, ignore this email and your password stays the same.\n"
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), sendTimeout)
		defer cancel()
		if err := s.Mail.Send(ctx, u.EmailAddress, "Reset your theTicketing password", text); err != nil {
			s.Log.Printf("sending a password reset email: %v", err)
		}
	}()
	return nil
}

// CheckReset returns ErrBadReset unless the token could still be used.
func (s *Service) CheckReset(ctx context.Context, token string) error {
	_, err := s.resetUser(ctx, token)
	return err
}

// ResetPassword sets a new password. That uses up the token and ends every
// login, because both are tied to the old password.
func (s *Service) ResetPassword(ctx context.Context, token, password string) error {
	u, err := s.resetUser(ctx, token)
	if err != nil {
		return err
	}
	if err := accounts.CheckPassword(password, u.UserName, u.EmailAddress); err != nil {
		return err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcryptCost)
	if err != nil {
		return err
	}
	err = s.Users.ChangePassword(ctx, u.ID, u.PasswordHash, string(hash))
	if errors.Is(err, accounts.ErrNotFound) {
		return accounts.ErrBadReset
	}
	return err
}

func (s *Service) resetUser(ctx context.Context, token string) (*accounts.User, error) {
	id := claimed(token)
	if uuid.Validate(id) != nil {
		return nil, accounts.ErrBadReset
	}
	u, err := s.Users.ByID(ctx, id)
	if errors.Is(err, accounts.ErrNotFound) {
		return nil, accounts.ErrBadReset
	}
	if err != nil {
		return nil, err
	}
	if !s.Tokens.VerifyReset(token, u) {
		return nil, accounts.ErrBadReset
	}
	return u, nil
}

// resetLimit counts the reset emails sent lately. The zero value is ready to
// use.
type resetLimit struct {
	mu   sync.Mutex
	sent []sentReset
}

type sentReset struct {
	userID string
	at     time.Time
}

func (l *resetLimit) allow(userID string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.sent = slices.DeleteFunc(l.sent, func(r sentReset) bool { return now.Sub(r.at) >= resetWindow })
	own := 0
	for _, r := range l.sent {
		if r.userID == userID {
			own++
		}
	}
	if own >= maxResets || len(l.sent) >= maxAllResets {
		return false
	}
	l.sent = append(l.sent, sentReset{userID, now})
	return true
}

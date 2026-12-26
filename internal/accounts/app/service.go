// Package app holds what people can do with accounts: sign up, log in, be
// recognised on later requests, reset a password and delete the account.
package app

import (
	"context"
	"errors"
	"log"
	"strings"
	"time"

	accounts "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/accounts/domain"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
)

const bcryptCost = 10

type Service struct {
	Users     accounts.Users
	Tokens    *Tokens
	Moderator accounts.Moderator

	Google Google // nil turns signing in with Google off

	Mail    Mailer      // nil turns password reset off
	SiteURL string      // where reset links point; needed with Mail
	Log     *log.Logger // for emails that fail to send; needed with Mail
	resets  resetLimit
}

// SignUp opens an account. It returns an *accounts.InvalidError for bad
// input, and ErrEmailTaken or ErrUserNameTaken for duplicates.
func (s *Service) SignUp(ctx context.Context, in accounts.SignUp) (*accounts.User, error) {
	in, err := in.Validated()
	if err != nil {
		return nil, err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(in.Password), bcryptCost)
	if err != nil {
		return nil, err
	}
	u := &accounts.User{
		ID:           uuid.NewString(),
		UserName:     in.UserName,
		EmailAddress: in.EmailAddress,
		CreatedAt:    time.Now(),
		PasswordHash: string(hash),
	}
	if err := s.Users.Add(ctx, u); err != nil {
		return nil, err
	}
	return u, nil
}

// LogIn checks credentials and returns a login token. An unknown email and a
// wrong password both give ErrBadCredentials, so callers can't reveal which
// emails have accounts.
func (s *Service) LogIn(ctx context.Context, email, password string) (string, error) {
	u, err := s.Users.ByEmail(ctx, strings.TrimSpace(email))
	if errors.Is(err, accounts.ErrNotFound) {
		return "", accounts.ErrBadCredentials
	}
	if err != nil {
		return "", err
	}
	if bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(password)) != nil {
		return "", accounts.ErrBadCredentials
	}
	return s.Tokens.Issue(u)
}

// Recognise returns the account a login token belongs to. It returns
// ErrNotFound if the token is forged or expired, or if the account was
// deleted or changed its password since.
func (s *Service) Recognise(ctx context.Context, token string) (*accounts.User, error) {
	id := claimed(token)
	if uuid.Validate(id) != nil {
		return nil, accounts.ErrNotFound
	}
	u, err := s.Users.ByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if !s.Tokens.Verify(token, u) {
		return nil, accounts.ErrNotFound
	}
	return u, nil
}

// Delete closes an account for good, along with everything that belongs to
// it. confirm is the password again or, for an account without one, its email
// address. It returns ErrBadCredentials when that is wrong. The moderator's account stays: whoever signed up with that address
// next would become the moderator.
func (s *Service) Delete(ctx context.Context, id, confirm string) error {
	u, err := s.Users.ByID(ctx, id)
	if err != nil {
		return err
	}
	confirmed := strings.EqualFold(strings.TrimSpace(confirm), u.EmailAddress)
	if u.HasPassword() {
		confirmed = bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(confirm)) == nil
	}
	if !confirmed {
		return accounts.ErrBadCredentials
	}
	if s.IsModerator(u) {
		return accounts.ErrIsModerator
	}
	return s.Users.Delete(ctx, id)
}

// IsModerator reports whether u reviews reported links. A nil user is a guest.
func (s *Service) IsModerator(u *accounts.User) bool { return s.Moderator.Is(u) }

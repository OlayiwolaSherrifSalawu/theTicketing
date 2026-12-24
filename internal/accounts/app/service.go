// Package app holds what people can do with accounts: sign up, log in and
// be recognised on later requests.
package app

import (
	"context"
	"errors"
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
	return s.Tokens.Issue(u.ID)
}

// User returns the account with this ID, or ErrNotFound.
func (s *Service) User(ctx context.Context, id string) (*accounts.User, error) {
	return s.Users.ByID(ctx, id)
}

// Delete closes an account for good, along with everything that belongs to
// it. It asks for the password again, and returns ErrBadCredentials when it is
// wrong. The moderator's account stays: whoever signed up with that address
// next would become the moderator.
func (s *Service) Delete(ctx context.Context, id, password string) error {
	u, err := s.Users.ByID(ctx, id)
	if err != nil {
		return err
	}
	if bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(password)) != nil {
		return accounts.ErrBadCredentials
	}
	if s.IsModerator(u) {
		return accounts.ErrIsModerator
	}
	return s.Users.Delete(ctx, id)
}

// IsModerator reports whether u reviews reported links. A nil user is a guest.
func (s *Service) IsModerator(u *accounts.User) bool { return s.Moderator.Is(u) }

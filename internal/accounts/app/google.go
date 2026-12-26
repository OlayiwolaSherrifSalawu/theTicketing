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

// Google is Google's sign-in service.
type Google interface {
	// URL is where to send someone to sign in.
	URL(state, nonce, challenge string) string
	// Identify returns who signed in, given what Google sent back with them.
	Identify(ctx context.Context, code, nonce, verifier string) (accounts.GoogleUser, error)
}

// HasGoogle reports whether people can sign in with Google.
func (s *Service) HasGoogle() bool { return s.Google != nil }

// LogInWithGoogle returns a login token for the account connected to this
// Google account, or ErrNotFound if there is none yet. It never goes by the
// email address: this site doesn't verify those, so the account that has it
// may be someone else's. ConnectGoogle settles that.
func (s *Service) LogInWithGoogle(ctx context.Context, who accounts.GoogleUser) (string, error) {
	u, err := s.Users.ByGoogleID(ctx, who.ID)
	if err != nil {
		return "", err
	}
	return s.Tokens.Issue(u)
}

// EmailInUse reports whether an account has this address.
func (s *Service) EmailInUse(ctx context.Context, email string) (bool, error) {
	_, err := s.Users.ByEmail(ctx, email)
	if errors.Is(err, accounts.ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}

// SignUpWithGoogle opens an account without a password and logs it in. It
// returns the same errors as SignUp.
func (s *Service) SignUpWithGoogle(ctx context.Context, who accounts.GoogleUser, userName string) (string, error) {
	userName, err := accounts.ValidUserName(userName)
	if err != nil {
		return "", err
	}
	u := &accounts.User{
		ID:           uuid.NewString(),
		UserName:     userName,
		EmailAddress: strings.ToLower(who.EmailAddress),
		CreatedAt:    time.Now(),
		PasswordHash: accounts.NoPassword,
		GoogleID:     who.ID,
	}
	if err := s.Users.Add(ctx, u); err != nil {
		return "", err
	}
	return s.Tokens.Issue(u)
}

// ConnectGoogle lets this Google account log in to the account that has its
// email address, and logs it in. The account's password proves both belong to
// the same person.
func (s *Service) ConnectGoogle(ctx context.Context, who accounts.GoogleUser, password string) (string, error) {
	u, err := s.Users.ByEmail(ctx, who.EmailAddress)
	if errors.Is(err, accounts.ErrNotFound) {
		return "", accounts.ErrBadCredentials
	}
	if err != nil {
		return "", err
	}
	if bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(password)) != nil {
		return "", accounts.ErrBadCredentials
	}
	if err := s.Users.SetGoogleID(ctx, u.ID, who.ID); err != nil {
		return "", err
	}
	return s.Tokens.Issue(u)
}

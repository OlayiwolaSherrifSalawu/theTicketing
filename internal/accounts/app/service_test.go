package app

import (
	"context"
	"errors"
	"strings"
	"testing"

	accounts "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/accounts/domain"
)

// memory is a Users that keeps accounts in a map, by email.
type memory map[string]*accounts.User

func (m memory) Add(_ context.Context, u *accounts.User) error {
	if m[u.EmailAddress] != nil {
		return accounts.ErrEmailTaken
	}
	m[u.EmailAddress] = u
	return nil
}

func (m memory) ByID(_ context.Context, id string) (*accounts.User, error) {
	for _, u := range m {
		if u.ID == id {
			return u, nil
		}
	}
	return nil, accounts.ErrNotFound
}

func (m memory) ByEmail(_ context.Context, email string) (*accounts.User, error) {
	if u := m[strings.ToLower(email)]; u != nil {
		return u, nil
	}
	return nil, accounts.ErrNotFound
}

func TestSignUpAndLogIn(t *testing.T) {
	tokens, err := NewTokens(strings.Repeat("s", MinSecretLen))
	if err != nil {
		t.Fatal(err)
	}
	users := memory{}
	s := &Service{Users: users, Tokens: tokens}
	ctx := context.Background()

	var invalid *accounts.InvalidError
	if _, err := s.SignUp(ctx, accounts.SignUp{UserName: "ada"}); !errors.As(err, &invalid) || len(users) != 0 {
		t.Errorf("invalid sign-up: %v, %d stored", err, len(users))
	}
	in := accounts.SignUp{UserName: "ada", EmailAddress: "Ada@Example.com", Password: "password1"}
	u, err := s.SignUp(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	if u.EmailAddress != "ada@example.com" || strings.Contains(u.PasswordHash, in.Password) {
		t.Errorf("stored %+v", u)
	}
	if _, err := s.SignUp(ctx, in); !errors.Is(err, accounts.ErrEmailTaken) {
		t.Errorf("same email again: %v", err)
	}

	token, err := s.LogIn(ctx, " ADA@example.com ", "password1")
	if err != nil {
		t.Fatal(err)
	}
	if id, ok := tokens.Verify(token); !ok || id != u.ID {
		t.Errorf("token is for %q, %v; want %q", id, ok, u.ID)
	}

	users["locked@example.com"] = &accounts.User{ID: "x", EmailAddress: "locked@example.com", PasswordHash: accounts.LockedPassword}
	for _, bad := range [][2]string{
		{"ada@example.com", "password2"},
		{"nobody@example.com", "password1"},
		{"locked@example.com", accounts.LockedPassword},
	} {
		if _, err := s.LogIn(ctx, bad[0], bad[1]); !errors.Is(err, accounts.ErrBadCredentials) {
			t.Errorf("log in as %s: %v", bad[0], err)
		}
	}
}

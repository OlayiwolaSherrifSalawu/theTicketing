package app

import (
	"context"
	"errors"
	"strings"
	"testing"

	accounts "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/accounts/domain"
)

func (m memory) ByGoogleID(_ context.Context, googleID string) (*accounts.User, error) {
	for _, u := range m {
		if u.GoogleID == googleID {
			return u, nil
		}
	}
	return nil, accounts.ErrNotFound
}

func (m memory) SetGoogleID(ctx context.Context, id, googleID string) error {
	u, err := m.ByID(ctx, id)
	if err == nil {
		u.GoogleID = googleID
	}
	return err
}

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

func (m memory) ChangePassword(ctx context.Context, id, oldHash, newHash string) error {
	u, err := m.ByID(ctx, id)
	if err != nil || u.PasswordHash != oldHash {
		return accounts.ErrNotFound
	}
	changed := *u
	changed.PasswordHash = newHash
	m[u.EmailAddress] = &changed
	return nil
}

func (m memory) Delete(ctx context.Context, id string) error {
	u, err := m.ByID(ctx, id)
	if err == nil {
		delete(m, u.EmailAddress)
	}
	return err
}

func TestDelete(t *testing.T) {
	users := memory{}
	s := &Service{Users: users, Moderator: accounts.NewModerator("boss@example.com")}
	ctx := context.Background()
	open := func(name string) string {
		u, err := s.SignUp(ctx, accounts.SignUp{UserName: name, EmailAddress: name + "@example.com", Password: "plum-kettle-42"})
		if err != nil {
			t.Fatal(err)
		}
		return u.ID
	}
	ada, boss := open("ada"), open("boss")
	for _, tt := range []struct {
		who, id, password string
		want              error
		left              int
	}{
		{"wrong password", ada, "amber-ladder-7", accounts.ErrBadCredentials, 2},
		{"no password", ada, "", accounts.ErrBadCredentials, 2},
		{"moderator", boss, "plum-kettle-42", accounts.ErrIsModerator, 2},
		{"member", ada, "plum-kettle-42", nil, 1},
		{"member again", ada, "plum-kettle-42", accounts.ErrNotFound, 1},
	} {
		if err := s.Delete(ctx, tt.id, tt.password); !errors.Is(err, tt.want) || len(users) != tt.left {
			t.Errorf("%s: %v with %d accounts left, want %v with %d", tt.who, err, len(users), tt.want, tt.left)
		}
	}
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
	in := accounts.SignUp{UserName: "ada", EmailAddress: "Ada@Example.com", Password: "plum-kettle-42"}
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

	token, err := s.LogIn(ctx, " ADA@example.com ", "plum-kettle-42")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := s.Recognise(ctx, token); err != nil || got.ID != u.ID {
		t.Errorf("token is for %+v, %v; want %q", got, err, u.ID)
	}

	users["locked@example.com"] = &accounts.User{ID: "x", EmailAddress: "locked@example.com", PasswordHash: accounts.LockedPassword}
	for _, bad := range [][2]string{
		{"ada@example.com", "amber-ladder-7"},
		{"nobody@example.com", "plum-kettle-42"},
		{"locked@example.com", accounts.LockedPassword},
	} {
		if _, err := s.LogIn(ctx, bad[0], bad[1]); !errors.Is(err, accounts.ErrBadCredentials) {
			t.Errorf("log in as %s: %v", bad[0], err)
		}
	}
}

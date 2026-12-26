// Package domain holds the rules about people's accounts: what makes a
// valid sign-up, and who moderates the site. It knows nothing about HTTP or
// the database.
package domain

import (
	"context"
	"errors"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	minPasswordBytes = 8
	maxPasswordBytes = 72 // bcrypt ignores everything past 72 bytes
)

var (
	ErrNotFound       = errors.New("account not found")
	ErrEmailTaken     = errors.New("email address already registered")
	ErrUserNameTaken  = errors.New("username already taken")
	ErrBadCredentials = errors.New("incorrect email or password")
	ErrBadReset       = errors.New("reset link expired or already used")
	ErrIsModerator    = errors.New("the moderator's account can't be deleted")
)

// User is a registered person.
type User struct {
	ID           string
	UserName     string
	EmailAddress string
	CreatedAt    time.Time
	PasswordHash string
	GoogleID     string // "" unless they sign in with Google
}

// HasPassword is false for people who only sign in with Google.
func (u *User) HasPassword() bool {
	return u.PasswordHash != NoPassword && u.PasswordHash != LockedPassword
}

// LockedPassword is a PasswordHash that no password matches, for accounts
// nobody should be able to log in to.
const LockedPassword = "!"

// NoPassword is the PasswordHash of someone who signs in with Google and has
// not chosen a password. No password matches it, but a reset can replace it.
const NoPassword = "-"

// Users stores accounts. Lookups return ErrNotFound when there is no match,
// and Add returns ErrEmailTaken or ErrUserNameTaken for duplicates.
type Users interface {
	Add(ctx context.Context, u *User) error
	ByID(ctx context.Context, id string) (*User, error)
	// ByEmail ignores upper and lower case.
	ByEmail(ctx context.Context, email string) (*User, error)
	ByGoogleID(ctx context.Context, googleID string) (*User, error)
	// SetGoogleID connects a Google account, in place of any earlier one.
	SetGoogleID(ctx context.Context, id, googleID string) error
	// ChangePassword replaces a password hash, or returns ErrNotFound if it is
	// no longer oldHash.
	ChangePassword(ctx context.Context, id, oldHash, newHash string) error
	// Delete removes the account and everything that belongs to it, or nothing.
	Delete(ctx context.Context, id string) error
}

// InvalidError says which part of a sign-up is wrong, in words that can be
// shown to the person signing up.
type InvalidError struct {
	Field   string
	Message string
}

func (e *InvalidError) Error() string { return e.Message }

// SignUp is what someone provides to open an account.
type SignUp struct {
	UserName     string
	EmailAddress string
	Password     string
}

// Validated returns the sign-up tidied up, or an *InvalidError for the first
// problem found.
func (s SignUp) Validated() (SignUp, error) {
	s.EmailAddress = normalEmail(s.EmailAddress)
	var err error
	if s.UserName, err = ValidUserName(s.UserName); err != nil {
		return s, err
	}
	if addr, err := mail.ParseAddress(s.EmailAddress); err != nil || addr.Address != s.EmailAddress {
		return s, &InvalidError{"emailAddress", "Enter a valid email address."}
	}
	return s, CheckPassword(s.Password)
}

// ValidUserName returns the name tidied up, or an *InvalidError.
func ValidUserName(name string) (string, error) {
	name = strings.TrimSpace(name)
	return name, checkUserName(name)
}

func checkUserName(name string) error {
	if n := utf8.RuneCountInString(name); n < 3 || n > 50 {
		return &InvalidError{"userName", "Username must be 3–50 characters."}
	}
	return nil
}

// CheckPassword returns an *InvalidError for a password nobody may choose.
func CheckPassword(password string) error {
	if len(password) < minPasswordBytes {
		return &InvalidError{"password", "Password must be at least 8 characters long."}
	}
	if len(password) > maxPasswordBytes {
		return &InvalidError{"password", "Password must be at most 72 bytes long."}
	}
	return nil
}

func normalEmail(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

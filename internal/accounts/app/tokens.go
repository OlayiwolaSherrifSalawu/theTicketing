package app

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"time"

	accounts "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/accounts/domain"
	"github.com/golang-jwt/jwt/v5"
)

const (
	// TokenLifetime is how long a login lasts.
	TokenLifetime = 12 * time.Hour

	// ResetLifetime is how long a password reset link works.
	ResetLifetime = time.Hour

	// GoogleLifetime is how long someone new from Google has to choose a
	// username, or prove an account is theirs.
	GoogleLifetime = 15 * time.Minute

	// MinSecretLen is the shortest signing key accepted for HS256. A short
	// or empty key makes tokens trivially forgeable.
	MinSecretLen = 32
)

// Tokens issues and checks the signed JWTs that keep people logged in, and
// the ones in password reset links. Both are tied to the account's current
// password, so changing it ends them.
type Tokens struct{ secret []byte }

func NewTokens(secret string) (*Tokens, error) {
	if len(secret) < MinSecretLen {
		return nil, fmt.Errorf("JWT secret must be at least %d bytes", MinSecretLen)
	}
	return &Tokens{[]byte(secret)}, nil
}

// Issue returns a token that identifies u until TokenLifetime passes or the
// password changes.
func (t *Tokens) Issue(u *accounts.User) (string, error) {
	return sign(u, TokenLifetime, t.key("login", u))
}

// Verify reports whether raw is a login token for u.
func (t *Tokens) Verify(raw string, u *accounts.User) bool {
	return verify(raw, u, t.key("login", u))
}

// IssueReset returns a token that lets its holder set u's password once.
func (t *Tokens) IssueReset(u *accounts.User) (string, error) {
	return sign(u, ResetLifetime, t.key("reset", u))
}

// VerifyReset reports whether raw is an unused reset token for u.
func (t *Tokens) VerifyReset(raw string, u *accounts.User) bool {
	return verify(raw, u, t.key("reset", u))
}

type googleClaims struct {
	jwt.RegisteredClaims
	Who  accounts.GoogleUser
	Next string
}

// IssueGoogle returns a token that remembers who signed in with Google, and
// where they were going, while they finish opening or connecting an account.
func (t *Tokens) IssueGoogle(who accounts.GoogleUser, next string) (string, error) {
	return jwt.NewWithClaims(jwt.SigningMethodHS256, googleClaims{
		jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(time.Now().Add(GoogleLifetime))}, who, next,
	}).SignedString(t.key("google", &accounts.User{}))
}

// ReadGoogle returns what IssueGoogle was given, or false.
func (t *Tokens) ReadGoogle(raw string) (who accounts.GoogleUser, next string, ok bool) {
	var c googleClaims
	_, err := jwt.ParseWithClaims(raw, &c, func(*jwt.Token) (any, error) { return t.key("google", &accounts.User{}), nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}), jwt.WithExpirationRequired())
	if err != nil || c.Who.ID == "" {
		return accounts.GoogleUser{}, "", false
	}
	return c.Who, c.Next, true
}

// key is the signing key for one purpose and one password. A token for one
// purpose is never valid for the other.
func (t *Tokens) key(purpose string, u *accounts.User) []byte {
	mac := hmac.New(sha256.New, t.secret)
	mac.Write([]byte(purpose + ":" + u.PasswordHash))
	return []byte(hex.EncodeToString(mac.Sum(nil)))
}

func sign(u *accounts.User, life time.Duration, key []byte) (string, error) {
	return jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"userID": u.ID,
		"exp":    time.Now().Add(life).Unix(),
	}).SignedString(key)
}

func verify(raw string, u *accounts.User, key []byte) bool {
	token, err := jwt.Parse(raw, func(*jwt.Token) (any, error) { return key, nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}), jwt.WithExpirationRequired())
	return err == nil && token.Valid && claimedID(token) == u.ID
}

// claimed is the user ID a token names. Nothing vouches for it until the
// token is verified against that user.
func claimed(raw string) string {
	token, _, err := jwt.NewParser().ParseUnverified(raw, jwt.MapClaims{})
	if err != nil {
		return ""
	}
	return claimedID(token)
}

func claimedID(token *jwt.Token) string {
	claims, _ := token.Claims.(jwt.MapClaims)
	id, _ := claims["userID"].(string)
	return id
}

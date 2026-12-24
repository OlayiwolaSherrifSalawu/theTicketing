package app

import (
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const (
	// TokenLifetime is how long a login lasts.
	TokenLifetime = 12 * time.Hour

	// MinSecretLen is the shortest signing key accepted for HS256. A short
	// or empty key makes tokens trivially forgeable.
	MinSecretLen = 32
)

// Tokens issues and checks the signed JWTs that keep people logged in.
type Tokens struct{ secret []byte }

func NewTokens(secret string) (*Tokens, error) {
	if len(secret) < MinSecretLen {
		return nil, fmt.Errorf("JWT secret must be at least %d bytes", MinSecretLen)
	}
	return &Tokens{[]byte(secret)}, nil
}

// Issue returns a token that identifies userID until TokenLifetime passes.
func (t *Tokens) Issue(userID string) (string, error) {
	return jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"userID": userID,
		"exp":    time.Now().Add(TokenLifetime).Unix(),
	}).SignedString(t.secret)
}

// Verify returns the user ID in a token, and false if the token is forged,
// expired or malformed.
func (t *Tokens) Verify(raw string) (string, bool) {
	token, err := jwt.Parse(raw, func(*jwt.Token) (any, error) { return t.secret, nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}), jwt.WithExpirationRequired())
	if err != nil || !token.Valid {
		return "", false
	}
	claims, _ := token.Claims.(jwt.MapClaims)
	userID, _ := claims["userID"].(string)
	return userID, userID != ""
}

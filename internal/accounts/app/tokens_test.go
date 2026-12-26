package app

import (
	"strings"
	"testing"
	"time"

	accounts "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/accounts/domain"
	"github.com/golang-jwt/jwt/v5"
)

// The bad tokens here use the right key, so each fails only for its own flaw.
func TestGoogleToken(t *testing.T) {
	tokens, _ := NewTokens(strings.Repeat("s", MinSecretLen))
	others, _ := NewTokens(strings.Repeat("o", MinSecretLen))
	who := accounts.GoogleUser{ID: "1", EmailAddress: "ada@example.com", Name: "Ada"}
	raw, err := tokens.IssueGoogle(who, "/x")
	if err != nil {
		t.Fatal(err)
	}
	if got, next, ok := tokens.ReadGoogle(raw); !ok || got != who || next != "/x" {
		t.Errorf("read back %+v, %q, %v", got, next, ok)
	}
	login, _ := tokens.Issue(&accounts.User{ID: "1"})
	forged, _ := others.IssueGoogle(who, "")
	for name, raw := range map[string]string{"login token": login, "another site's": forged, "empty": ""} {
		if _, _, ok := tokens.ReadGoogle(raw); ok {
			t.Errorf("%s was accepted", name)
		}
	}
	if tokens.Verify(raw, &accounts.User{}) {
		t.Error("works as a login token")
	}
}

func TestTokens(t *testing.T) {
	tokens, err := NewTokens(strings.Repeat("s", MinSecretLen))
	if err != nil {
		t.Fatal(err)
	}
	u := &accounts.User{ID: "u1", PasswordHash: "hash"}
	future, past := time.Now().Add(time.Minute).Unix(), time.Now().Add(-time.Minute).Unix()
	craft := func(method jwt.SigningMethod, key any, claims jwt.MapClaims) string {
		s, err := jwt.NewWithClaims(method, claims).SignedString(key)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	for _, purpose := range []struct {
		name   string
		issue  func(*accounts.User) (string, error)
		verify func(string, *accounts.User) bool
	}{{"login", tokens.Issue, tokens.Verify}, {"reset", tokens.IssueReset, tokens.VerifyReset}} {
		key := tokens.key(purpose.name, u)
		issued, err := purpose.issue(u)
		if err != nil {
			t.Fatal(err)
		}
		for _, tt := range []struct {
			name, token string
			user        *accounts.User
			want        bool
		}{
			{"issued", issued, u, true},
			{"made by hand", craft(jwt.SigningMethodHS256, key, jwt.MapClaims{"userID": "u1", "exp": future}), u, true},
			{"expired", craft(jwt.SigningMethodHS256, key, jwt.MapClaims{"userID": "u1", "exp": past}), u, false},
			{"no expiry", craft(jwt.SigningMethodHS256, key, jwt.MapClaims{"userID": "u1"}), u, false},
			{"other algorithm", craft(jwt.SigningMethodHS512, key, jwt.MapClaims{"userID": "u1", "exp": future}), u, false},
			{"no signature", craft(jwt.SigningMethodNone, jwt.UnsafeAllowNoneSignatureType, jwt.MapClaims{"userID": "u1", "exp": future}), u, false},
			{"someone else", issued, &accounts.User{ID: "u2", PasswordHash: "hash"}, false},
			{"password changed", issued, &accounts.User{ID: "u1", PasswordHash: "new"}, false},
		} {
			if got := purpose.verify(tt.token, tt.user); got != tt.want {
				t.Errorf("%s token, %s: %v, want %v", purpose.name, tt.name, got, tt.want)
			}
		}
	}
	if login, _ := tokens.Issue(u); tokens.VerifyReset(login, u) {
		t.Error("a login token can reset a password")
	}
}

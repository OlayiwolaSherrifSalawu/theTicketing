package google

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func TestURL(t *testing.T) {
	u, err := url.Parse(New("me", "hidden", "https://tickets.example/").URL("S", "N", "C"))
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	for k, want := range map[string]string{"client_id": "me", "redirect_uri": "https://tickets.example/auth/google/callback",
		"response_type": "code", "scope": "openid email profile", "state": "S", "nonce": "N", "code_challenge": "C", "code_challenge_method": "S256"} {
		if q.Get(k) != want {
			t.Errorf("%s = %q, want %q", k, q.Get(k), want)
		}
	}
	if u.Host != "accounts.google.com" || strings.Contains(u.String(), "hidden") {
		t.Errorf("URL = %s", u)
	}
}

func TestIdentify(t *testing.T) {
	var claims jwt.MapClaims
	var sent url.Values
	refuse := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		sent = r.PostForm
		if refuse {
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte(`{"error":"invalid_grant","error_description":"Bad Request"}`))
			return
		}
		token, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte("any"))
		json.NewEncoder(w).Encode(map[string]string{"id_token": token})
	}))
	defer srv.Close()
	s := New("me", "hidden", "https://tickets.example")
	s.TokenURL = srv.URL

	tests := []struct {
		name   string
		change jwt.MapClaims
		ok     bool
	}{
		{"good", nil, true},
		{"short issuer", jwt.MapClaims{"iss": "accounts.google.com"}, true},
		{"verified as text", jwt.MapClaims{"email_verified": "true"}, true},
		{"another issuer", jwt.MapClaims{"iss": "https://evil.example"}, false},
		{"another app", jwt.MapClaims{"aud": "them"}, false},
		{"expired", jwt.MapClaims{"exp": time.Now().Add(-time.Hour).Unix()}, false},
		{"no expiry", jwt.MapClaims{"exp": nil}, false},
		{"another sign-in", jwt.MapClaims{"nonce": "X"}, false},
		{"no nonce", jwt.MapClaims{"nonce": nil}, false},
		{"unverified email", jwt.MapClaims{"email_verified": false}, false},
		{"email not mentioned as verified", jwt.MapClaims{"email_verified": nil}, false},
		{"no ID", jwt.MapClaims{"sub": ""}, false},
		{"no email", jwt.MapClaims{"email": ""}, false},
	}
	for _, tt := range tests {
		claims = jwt.MapClaims{"iss": "https://accounts.google.com", "aud": "me", "sub": "123", "email": "Ada@Example.com",
			"email_verified": true, "name": "Ada Obi", "given_name": "Ada", "nonce": "N", "exp": time.Now().Add(time.Hour).Unix()}
		for k, v := range tt.change {
			if claims[k] = v; v == nil {
				delete(claims, k)
			}
		}
		who, err := s.Identify(t.Context(), "code", "N", "V")
		if (err == nil) != tt.ok {
			t.Errorf("%s: %+v, %v", tt.name, who, err)
		}
		if tt.ok && (who.ID != "123" || who.EmailAddress != "ada@example.com" || who.Name != "Ada") {
			t.Errorf("%s: %+v", tt.name, who)
		}
		if !tt.ok && who.ID != "" {
			t.Errorf("%s: refused but named %+v", tt.name, who)
		}
	}
	for k, want := range map[string]string{"code": "code", "client_id": "me", "client_secret": "hidden", "code_verifier": "V",
		"grant_type": "authorization_code", "redirect_uri": "https://tickets.example/auth/google/callback"} {
		if sent.Get(k) != want {
			t.Errorf("sent %s = %q, want %q", k, sent.Get(k), want)
		}
	}
	refuse = true
	if _, err := s.Identify(t.Context(), "used", "N", "V"); err == nil || !strings.Contains(err.Error(), "invalid_grant") || strings.Contains(err.Error(), "hidden") {
		t.Errorf("refused code: %v", err)
	}
}

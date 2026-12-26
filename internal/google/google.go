// Package google signs people in with their Google account. It is the only
// code that talks to Google's sign-in service.
package google

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	accounts "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/accounts/domain"
	"github.com/golang-jwt/jwt/v5"
)

// CallbackPath is where Google sends people back to. The site's address with
// this path must be an authorized redirect URI of the OAuth client.
const CallbackPath = "/auth/google/callback"

// From https://accounts.google.com/.well-known/openid-configuration.
var (
	authURL  = "https://accounts.google.com/o/oauth2/v2/auth"
	tokenURL = "https://oauth2.googleapis.com/token"
)

// SignIn is an OAuth client of Google's.
type SignIn struct {
	AuthURL, TokenURL string
	clientID, secret  string
	redirectURL       string
	client            *http.Client
}

// New returns a client that brings people back to siteURL.
func New(clientID, secret, siteURL string) *SignIn {
	return &SignIn{authURL, tokenURL, clientID, secret, strings.TrimRight(siteURL, "/") + CallbackPath, &http.Client{Timeout: 10 * time.Second}}
}

// URL is the Google page that asks someone to sign in.
func (s *SignIn) URL(state, nonce, challenge string) string {
	return s.AuthURL + "?" + url.Values{
		"client_id":             {s.clientID},
		"redirect_uri":          {s.redirectURL},
		"response_type":         {"code"},
		"scope":                 {"openid email profile"},
		"state":                 {state},
		"nonce":                 {nonce},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
		"prompt":                {"select_account"},
	}.Encode()
}

// Identify trades the code Google sent back for who signed in.
func (s *SignIn) Identify(ctx context.Context, code, nonce, verifier string) (accounts.GoogleUser, error) {
	var who accounts.GoogleUser
	form := url.Values{
		"code":          {code},
		"client_id":     {s.clientID},
		"client_secret": {s.secret},
		"redirect_uri":  {s.redirectURL},
		"grant_type":    {"authorization_code"},
		"code_verifier": {verifier},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.TokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return who, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := s.client.Do(req)
	if err != nil {
		return who, err
	}
	defer resp.Body.Close()
	var reply struct {
		IDToken     string `json:"id_token"`
		Error       string `json:"error"`
		Description string `json:"error_description"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&reply); err != nil {
		return who, fmt.Errorf("google: %s: %w", resp.Status, err)
	}
	if resp.StatusCode != http.StatusOK {
		return who, fmt.Errorf("google: %s: %s: %s", resp.Status, reply.Error, reply.Description)
	}
	return s.read(reply.IDToken, nonce)
}

type claims struct {
	jwt.RegisteredClaims
	Nonce         string `json:"nonce"`
	Email         string `json:"email"`
	EmailVerified any    `json:"email_verified"` // Google documents "true" and sends true
	Name          string `json:"name"`
	GivenName     string `json:"given_name"`
}

// read checks an ID token's claims. Its signature isn't checked: the token
// came straight from Google over HTTPS, which Google says is proof enough. So
// never use this on a token that came through a browser.
func (s *SignIn) read(idToken, nonce string) (accounts.GoogleUser, error) {
	var c claims
	if _, _, err := jwt.NewParser().ParseUnverified(idToken, &c); err != nil {
		return accounts.GoogleUser{}, fmt.Errorf("google: ID token: %w", err)
	}
	err := jwt.NewValidator(jwt.WithAudience(s.clientID), jwt.WithExpirationRequired(), jwt.WithLeeway(time.Minute)).Validate(&c)
	switch {
	case err != nil:
		return accounts.GoogleUser{}, fmt.Errorf("google: ID token: %w", err)
	case c.Issuer != "https://accounts.google.com" && c.Issuer != "accounts.google.com":
		return accounts.GoogleUser{}, errors.New("google: ID token is from someone else")
	case nonce == "" || c.Nonce != nonce:
		return accounts.GoogleUser{}, errors.New("google: ID token is for another sign-in")
	case c.Subject == "" || c.Email == "":
		return accounts.GoogleUser{}, errors.New("google: ID token names nobody")
	case fmt.Sprint(c.EmailVerified) != "true":
		return accounts.GoogleUser{}, errors.New("google: the email address isn't verified")
	}
	return accounts.GoogleUser{ID: c.Subject, EmailAddress: strings.ToLower(c.Email), Name: cmp.Or(c.GivenName, c.Name)}, nil
}

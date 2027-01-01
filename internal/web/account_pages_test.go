package web

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	accounts "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/accounts/domain"
)

// brokenUsers is an account store whose database is down.
type brokenUsers struct{ accounts.Users }

var errDown = errors.New("connection refused to db-host")

func (brokenUsers) Add(context.Context, *accounts.User) error { return errDown }
func (brokenUsers) ByEmail(context.Context, string) (*accounts.User, error) {
	return nil, errDown
}

func (brokenUsers) ByID(context.Context, string) (*accounts.User, error) { return nil, errDown }

// noUsers is a store with nobody in it.
type noUsers struct{ accounts.Users }

func (noUsers) ByEmail(context.Context, string) (*accounts.User, error) {
	return nil, accounts.ErrNotFound
}

func (noUsers) ByID(context.Context, string) (*accounts.User, error) {
	return nil, accounts.ErrNotFound
}

// An outage must not be blamed on the person's password, and the reply needs
// the mark that makes the page show it.
func TestAccountFormsDuringOutage(t *testing.T) {
	app := newTestApp(t)
	router := app.Routes()
	const body = `{"emailAddress":"ada@example.com","userName":"ada","password":"plum-kettle-42","confirmPassword":"plum-kettle-42"}`
	post := func(path string) (*httptest.ResponseRecorder, string) {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, path, strings.NewReader(body)))
		return rec, rec.Body.String()
	}

	app.Accounts.Users = brokenUsers{}
	for path, want := range map[string]string{"/login-form": "a problem on our side", "/signup": "Something went wrong creating your account"} {
		rec, page := post(path)
		if rec.Code != http.StatusInternalServerError || rec.Header().Get("X-Form-Error") == "" {
			t.Errorf("%s: status %d, X-Form-Error %q", path, rec.Code, rec.Header().Get("X-Form-Error"))
		}
		if !strings.Contains(page, want) || !strings.Contains(page, `value="ada@example.com"`) || strings.Contains(page, "Incorrect") || strings.Contains(page, "db-host") {
			t.Errorf("%s shows:\n%s", path, page)
		}
	}

	app.Accounts.Users = noUsers{}
	if rec, page := post("/login-form"); rec.Code != http.StatusUnauthorized || rec.Header().Get("X-Form-Error") != "" || !strings.Contains(page, "Incorrect email or password.") {
		t.Errorf("unknown email: %d\n%s", rec.Code, page)
	}
}

func TestPolicyPages(t *testing.T) {
	app := newTestApp(t)
	router := app.Routes()
	get := func(path string) string {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK {
			t.Errorf("%s = %d", path, rec.Code)
		}
		return rec.Body.String()
	}
	for path, title := range map[string]string{"/terms": "Terms of Service", "/privacy": "Privacy Policy"} {
		if !strings.Contains(get("/signup"), `href="`+path+`"`) {
			t.Errorf("sign-up doesn't link to %s", path)
		}
		app.ContactEmail = ""
		if page := get(path); !strings.Contains(page, title+"</h1>") || strings.Contains(page, "mailto:") {
			t.Errorf("%s without a contact address is wrong", path)
		}
		app.ContactEmail = "help@example.com"
		if !strings.Contains(get(path), "mailto:help@example.com") {
			t.Errorf("%s doesn't show the contact address", path)
		}
	}
}

// A typo in a password you can't see must not become your password.
func TestSignupConfirmsPassword(t *testing.T) {
	app := newTestApp(t)
	app.Accounts.Users = brokenUsers{} // reaching the store would be a 500
	for _, confirm := range []string{"passwrod1", ""} {
		rec := httptest.NewRecorder()
		app.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/signup", strings.NewReader(
			`{"emailAddress":"ada@example.com","userName":"ada","password":"plum-kettle-42","confirmPassword":"`+confirm+`"}`)))
		page := rec.Body.String()
		if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(page, "Passwords don&#39;t match") || !strings.Contains(page, `value="ada@example.com"`) || strings.Contains(page, "plum-kettle-42") {
			t.Errorf("confirming with %q: %d\n%s", confirm, rec.Code, page)
		}
	}
}

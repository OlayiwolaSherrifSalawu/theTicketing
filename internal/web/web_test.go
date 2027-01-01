package web

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	accountsapp "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/accounts/app"
	accounts "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/accounts/domain"
	discoveryapp "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/discovery/app"
	discovery "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/discovery/domain"
	friendsapp "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/friends/app"
	friends "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/friends/domain"
	ticketingapp "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/ticketing/app"
	ticketing "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/ticketing/domain"
	"github.com/OlayiwolaSherrifSalawu/theTicketing.git/web"
	"github.com/golang-jwt/jwt/v5"
)

const testSecret = "test-secret-that-is-at-least-32-bytes-long"

// anyUser is an account store where every ID has an account.
type anyUser struct{ accounts.Users }

func (anyUser) ByID(_ context.Context, id string) (*accounts.User, error) {
	return &accounts.User{ID: id, UserName: "ada", EmailAddress: "ada@example.com"}, nil
}

// noEvents is a store without any.
type noEvents struct{ ticketing.Events }

func (noEvents) List(context.Context, ticketing.Filter) ([]*ticketing.Event, error) { return nil, nil }

// noListings is a store whose cities were fetched lately and had no events.
type noListings struct{ discovery.Listings }

func (noListings) Claim(context.Context, string) (bool, error) { return false, nil }
func (noListings) Status(context.Context, string) (discovery.Status, error) {
	return discovery.Status{}, nil
}
func (noListings) Search(context.Context, discovery.Query) ([]discovery.Event, error) {
	return nil, nil
}

// noFriends is a store where nobody knows anyone.
type noFriends struct{ friends.Store }

func (noFriends) Waiting(context.Context, string) (int, error) { return 0, nil }

// newTestApp builds an Application that has members but no events. Only use
// it for paths that are rejected before any other query runs.
func newTestApp(t *testing.T) *Application {
	t.Helper()
	tokens, err := accountsapp.NewTokens(testSecret)
	if err != nil {
		t.Fatal(err)
	}
	templates, err := web.NewTemplateCache()
	if err != nil {
		t.Fatal(err)
	}
	return &Application{
		Accounts:    &accountsapp.Service{Tokens: tokens, Users: anyUser{}},
		Ticketing:   &ticketingapp.Service{Events: noEvents{}},
		Discovery:   &discoveryapp.Service{Listings: noListings{}},
		Friends:     &friendsapp.Service{Store: noFriends{}},
		Templates:   templates,
		InfoLogger:  log.New(io.Discard, "", 0),
		ErroMessage: log.New(io.Discard, "", 0),
	}
}

func signed(t *testing.T, method jwt.SigningMethod, key any, claims jwt.MapClaims) string {
	t.Helper()
	s, err := jwt.NewWithClaims(method, claims).SignedString(key)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestRequireAuthentication(t *testing.T) {
	app := newTestApp(t)
	var gotUser string
	h := app.RequireAuthentication(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUser, _ = extractUserFromContext(r.Context())
	}))
	future := time.Now().Add(time.Hour).Unix()
	const u1, u2 = "11111111-1111-1111-1111-111111111111", "22222222-2222-2222-2222-222222222222"
	valid, err := app.Accounts.Tokens.Issue(&accounts.User{ID: u1})
	if err != nil {
		t.Fatal(err)
	}
	reset, _ := app.Accounts.Tokens.IssueReset(&accounts.User{ID: u1})
	stale, _ := app.Accounts.Tokens.Issue(&accounts.User{ID: u1, PasswordHash: "an old password"})

	tests := []struct {
		name   string
		token  string
		status int
	}{
		{"missing", "", http.StatusUnauthorized},
		{"garbage", "not-a-jwt", http.StatusUnauthorized},
		{"expired", signed(t, jwt.SigningMethodHS256, []byte(testSecret), jwt.MapClaims{"userID": u1, "exp": time.Now().Add(-time.Hour).Unix()}), http.StatusUnauthorized},
		{"no exp", signed(t, jwt.SigningMethodHS256, []byte(testSecret), jwt.MapClaims{"userID": u1}), http.StatusUnauthorized},
		{"wrong key", signed(t, jwt.SigningMethodHS256, []byte("another-secret-of-at-least-32-bytes!!"), jwt.MapClaims{"userID": u1, "exp": future}), http.StatusUnauthorized},
		{"wrong alg", signed(t, jwt.SigningMethodHS512, []byte(testSecret), jwt.MapClaims{"userID": u1, "exp": future}), http.StatusUnauthorized},
		{"alg none", signed(t, jwt.SigningMethodNone, jwt.UnsafeAllowNoneSignatureType, jwt.MapClaims{"userID": u1, "exp": future}), http.StatusUnauthorized},
		{"non-string user", signed(t, jwt.SigningMethodHS256, []byte(testSecret), jwt.MapClaims{"userID": 42, "exp": future}), http.StatusUnauthorized},
		{"unbound key", signed(t, jwt.SigningMethodHS256, []byte(testSecret), jwt.MapClaims{"userID": u1, "exp": future}), http.StatusUnauthorized},
		{"reset link", reset, http.StatusUnauthorized},
		{"password changed", stale, http.StatusUnauthorized},
		{"valid", valid, http.StatusOK},
	}
	for _, tt := range tests {
		gotUser = ""
		req := httptest.NewRequest(http.MethodPost, "/x", nil)
		if tt.token != "" {
			req.Header.Set("Authorization", "Bearer "+tt.token)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != tt.status {
			t.Errorf("%s: status %d, want %d", tt.name, rec.Code, tt.status)
		}
		if tt.status == http.StatusOK && gotUser != u1 {
			t.Errorf("%s: user in context = %q, want %q", tt.name, gotUser, u1)
		}
	}

	// The cookie works too, and an issued token is accepted.
	token, err := app.Accounts.Tokens.Issue(&accounts.User{ID: u2})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.AddCookie(&http.Cookie{Name: "access", Value: token})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || gotUser != u2 {
		t.Errorf("cookie auth: status %d user %q", rec.Code, gotUser)
	}

	// A valid token stops working once its account is gone, but an outage
	// isn't mistaken for that.
	for want, users := range map[int]accounts.Users{http.StatusUnauthorized: noUsers{}, http.StatusInternalServerError: brokenUsers{}} {
		app.Accounts.Users = users
		rec = httptest.NewRecorder()
		if h.ServeHTTP(rec, req); rec.Code != want {
			t.Errorf("%T: status %d, want %d", users, rec.Code, want)
		}
	}

	// A browser navigating to a page is sent to the login screen.
	req = httptest.NewRequest(http.MethodGet, "/dashboard", nil)
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/login?next=%2Fdashboard" {
		t.Errorf("browser redirect: status %d location %q", rec.Code, rec.Header().Get("Location"))
	}
}

func TestRecoverPanic(t *testing.T) {
	app := newTestApp(t)
	app.ErroMessage.SetOutput(new(strings.Builder))
	h := app.RecoverPanic(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("boom") }))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Errorf("status %d, want 500", rec.Code)
	}
}

// TestRejectedBeforeDatabase drives the full router for requests that must
// fail before any query runs (the test app has no database).
func TestRejectedBeforeDatabase(t *testing.T) {
	app := newTestApp(t)
	app.InfoLogger.SetOutput(new(strings.Builder))
	router := app.Routes()
	token, _ := app.Accounts.Tokens.Issue(&accounts.User{ID: "11111111-1111-1111-1111-111111111111"})

	tests := []struct {
		method, path, body string
		authed             bool
		status             int
		field              string
	}{
		{"POST", "/events", `{}`, false, http.StatusUnauthorized, ""},
		{"GET", "/me", "", false, http.StatusUnauthorized, ""},
		{"GET", "/me/tickets", "", false, http.StatusUnauthorized, ""},
		{"POST", "/events/abc/tickets", `{"quantity":1}`, false, http.StatusUnauthorized, ""},
		{"POST", "/events", `{not json`, true, http.StatusBadRequest, ""},
		{"POST", "/events", `{"eventName":"x"}`, true, http.StatusUnprocessableEntity, "location"},
		{"PUT", "/events/not-a-uuid", `{}`, true, http.StatusNotFound, ""},
		{"GET", "/events/not-a-uuid", "", false, http.StatusNotFound, ""},
		{"POST", "/events/11111111-1111-1111-1111-111111111111/tickets", `{"quantity":0}`, true, http.StatusUnprocessableEntity, "quantity"},
		{"POST", "/events/11111111-1111-1111-1111-111111111111/tickets", `{"quantity":11}`, true, http.StatusUnprocessableEntity, "quantity"},
		{"DELETE", "/tickets/nope", "", true, http.StatusNotFound, ""},
		{"POST", "/createUser", `{"userName":"ola","emailAddress":"bad","password":"plum-kettle-42"}`, false, http.StatusUnprocessableEntity, "emailAddress"},
		{"GET", "/events?limit=0", "", false, http.StatusBadRequest, "limit"},
		{"GET", "/events?page=x", "", false, http.StatusBadRequest, "page"},
	}
	for _, tt := range tests {
		req := httptest.NewRequest(tt.method, tt.path, strings.NewReader(tt.body))
		if tt.authed {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != tt.status {
			t.Errorf("%s %s: status %d, want %d (body %q)", tt.method, tt.path, rec.Code, tt.status, rec.Body.String())
			continue
		}
		if tt.field != "" {
			var e apiError
			if err := json.Unmarshal(rec.Body.Bytes(), &e); err != nil || e.Field != tt.field {
				t.Errorf("%s %s: error body %q, want field %q", tt.method, tt.path, rec.Body.String(), tt.field)
			}
		}
	}
}

func TestLogout(t *testing.T) {
	app := newTestApp(t)
	req := httptest.NewRequest(http.MethodPost, "/logout", nil)
	req.Header.Set("HX-Request", "true")
	rec := httptest.NewRecorder()
	app.LogoutHandler(rec, req)
	if rec.Code != http.StatusNoContent || rec.Header().Get("HX-Redirect") != "/" {
		t.Errorf("status %d, HX-Redirect %q", rec.Code, rec.Header().Get("HX-Redirect"))
	}
	cookies := rec.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != "access" || cookies[0].MaxAge >= 0 {
		t.Errorf("logout cookie = %+v, want an expired access cookie", cookies)
	}
}

func TestBuildEventCard(t *testing.T) {
	card := buildEventCard(&ticketing.Event{Id: "e1", EventName: "Gig", AvailableTickets: 0, Category: "Arts", PriceCents: 2550})
	if card.Status != "Sold out" || card.Category != "Arts" || card.PriceLabel != "$25.50" {
		t.Errorf("card = %+v", card)
	}
	if card.ImageURL != web.Photo("Arts", "e1") {
		t.Errorf("without a picture of its own it should use the category's, got %q", card.ImageURL)
	}
	card = buildEventCard(&ticketing.Event{Id: "e2", AvailableTickets: 3, ImageURL: "https://x/y.jpg"})
	if card.Status != "3 left" || card.PriceLabel != "Free" || card.ImageURL != "https://x/y.jpg" {
		t.Errorf("card = %+v", card)
	}
}

func TestHealthHandlerReportsDatabaseDown(t *testing.T) {
	app := newTestApp(t)
	app.PingDB = func(context.Context) error { return errors.New("connection refused") }
	rec := httptest.NewRecorder()
	app.HealthHandler(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 503", rec.Code)
	}
}

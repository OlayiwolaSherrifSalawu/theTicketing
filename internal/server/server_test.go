package server

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/database"
	discovery "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/discovery/domain"
	"github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/web"
	"github.com/google/uuid"
)

type nothingListed struct{}

func (nothingListed) City(context.Context, *discovery.City) ([]discovery.Event, error) {
	return nil, nil
}

const testSecret = "test-secret-that-is-at-least-32-bytes-long"

// openApp puts the whole site together on TEST_DATABASE_URL, or skips.
func openApp(t *testing.T) (*web.Application, *sql.DB) {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	db, err := sql.Open("postgres", url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() }) // registered first, so it runs after the row cleanups
	if err := database.Migrate(db, "../../database"); err != nil {
		t.Fatal(err)
	}
	app, err := New(db, testSecret)
	if err != nil {
		t.Fatal(err)
	}
	app.Discovery.Finder = nothingListed{} // tests stay off other sites
	return app, db
}

// loginToken is a login token for the account with this ID.
func loginToken(t *testing.T, app *web.Application, userID string) string {
	t.Helper()
	u, err := app.Accounts.Users.ByID(t.Context(), userID)
	if err != nil {
		t.Fatal(err)
	}
	token, err := app.Accounts.Tokens.Issue(u)
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func TestSiteURL(t *testing.T) {
	t.Setenv("SiteURL", "")
	t.Setenv("RENDER_EXTERNAL_URL", "")
	if got := siteURL(); got != "http://localhost:4000" {
		t.Errorf("by default = %q", got)
	}
	t.Setenv("RENDER_EXTERNAL_URL", "https://x.onrender.com")
	if got := siteURL(); got != "https://x.onrender.com" {
		t.Errorf("on Render = %q", got)
	}
	t.Setenv("SiteURL", "https://tickets.example.com")
	if got := siteURL(); got != "https://tickets.example.com" {
		t.Errorf("when set = %q", got)
	}
}

func TestNewRejectsWeakSecret(t *testing.T) {
	for _, secret := range []string{"", "short"} {
		if _, err := New(&sql.DB{}, secret); err == nil {
			t.Errorf("New(%q) succeeded; want error", secret)
		}
	}
}

func TestDefaultListenAddr(t *testing.T) {
	t.Setenv("PORT", "")
	if got := defaultListenAddr(); got != ":4000" {
		t.Errorf("without PORT = %q, want :4000", got)
	}
	t.Setenv("PORT", "10000")
	if got := defaultListenAddr(); got != ":10000" {
		t.Errorf("with PORT=10000 = %q, want :10000", got)
	}
}

// TestEndToEnd drives the real router against TEST_DATABASE_URL: signup,
// login cookie, event CRUD with ownership, booking, cancelling, logout.
func TestEndToEnd(t *testing.T) {
	app, db := openApp(t)
	app.SecureCookies = false // httptest serves plain http
	app.InfoLogger.SetOutput(io.Discard)
	srv := httptest.NewServer(app.Routes())
	defer srv.Close()

	type client struct {
		*http.Client
		email string
	}
	newClient := func(t *testing.T) client {
		jar, _ := cookiejar.New(nil)
		id := uuid.NewString()
		c := client{&http.Client{Jar: jar}, id + "@example.com"}
		t.Cleanup(func() { db.Exec("DELETE FROM users WHERE email_address = $1", c.email) })
		return c
	}
	do := func(t *testing.T, c client, method, path string, body any, wantStatus int, out any) {
		t.Helper()
		var r io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			r = bytes.NewReader(b)
		}
		req, _ := http.NewRequest(method, srv.URL+path, r)
		resp, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != wantStatus {
			t.Fatalf("%s %s: status %d, want %d; body %s", method, path, resp.StatusCode, wantStatus, raw)
		}
		if out != nil {
			if err := json.Unmarshal(raw, out); err != nil {
				t.Fatalf("%s %s: decoding %s: %v", method, path, raw, err)
			}
		}
	}
	signupAndLogin := func(t *testing.T, c client) {
		t.Helper()
		name := "u" + strings.ReplaceAll(c.email[:12], "-", "")
		user := map[string]string{"userName": name, "emailAddress": c.email, "password": "plum-kettle-42"}
		do(t, c, "POST", "/createUser", user, http.StatusCreated, nil)
		do(t, c, "POST", "/createUser", user, http.StatusConflict, nil)
		do(t, c, "POST", "/login", map[string]string{"emailAddress": c.email, "password": "wrong-password"}, http.StatusUnauthorized, nil)
		var tok map[string]string
		do(t, c, "POST", "/login", map[string]string{"emailAddress": strings.ToUpper(c.email), "password": "plum-kettle-42"}, http.StatusOK, &tok)
		if tok["token"] == "" {
			t.Fatal("login returned no token")
		}
	}

	// The sign-up page logs you in and takes you where you were going.
	newcomer := newClient(t)
	form, _ := json.Marshal(map[string]string{"userName": "n" + newcomer.email[:8], "emailAddress": newcomer.email,
		"password": "plum-kettle-42", "confirmPassword": "plum-kettle-42", "next": "/my/tickets"})
	joined, err := newcomer.Post(srv.URL+"/signup", "application/json", bytes.NewReader(form))
	if err != nil {
		t.Fatal(err)
	}
	joined.Body.Close()
	if joined.StatusCode != http.StatusOK || joined.Header.Get("HX-Redirect") != "/my/tickets" {
		t.Errorf("sign-up form: %d, goes to %q", joined.StatusCode, joined.Header.Get("HX-Redirect"))
	}
	do(t, newcomer, "GET", "/me", nil, http.StatusOK, nil)

	organizer, buyer := newClient(t), newClient(t)
	signupAndLogin(t, organizer)
	signupAndLogin(t, buyer)

	// The login cookie alone must authenticate.
	var me map[string]any
	do(t, organizer, "GET", "/me", nil, http.StatusOK, &me)
	if me["emailAddress"] != organizer.email || me["password"] != nil {
		t.Errorf("/me = %v", me)
	}

	newEvent := map[string]any{
		"eventName": "E2E " + uuid.NewString()[:8], "location": "Lagos",
		"date": time.Now().Add(48 * time.Hour).Format(time.RFC3339), "totalCapacity": 5,
		"priceCents": 1000, "category": "tech",
	}
	var event map[string]any
	do(t, organizer, "POST", "/events", newEvent, http.StatusCreated, &event)
	id := event["id"].(string)
	t.Cleanup(func() { db.Exec("DELETE FROM events WHERE id = $1", id) })
	if event["category"] != "Tech" || event["availableTickets"].(float64) != 5 {
		t.Errorf("created event = %v", event)
	}

	do(t, buyer, "GET", "/events/"+id, nil, http.StatusOK, nil)
	var mine []map[string]any
	do(t, organizer, "GET", "/me/events", nil, http.StatusOK, &mine)
	if len(mine) != 1 || mine[0]["id"] != id {
		t.Errorf("/me/events = %v", mine)
	}
	do(t, buyer, "PUT", "/events/"+id, newEvent, http.StatusForbidden, nil)
	do(t, buyer, "DELETE", "/events/"+id, nil, http.StatusForbidden, nil)

	var ticket map[string]any
	do(t, buyer, "POST", "/events/"+id+"/tickets", map[string]int{"quantity": 2}, http.StatusCreated, &ticket)
	if ticket["totalCents"].(float64) != 2000 {
		t.Errorf("ticket = %v", ticket)
	}
	do(t, buyer, "POST", "/events/"+id+"/tickets", map[string]int{"quantity": 4}, http.StatusConflict, nil)
	do(t, buyer, "GET", "/events/"+id, nil, http.StatusOK, &event)
	if event["availableTickets"].(float64) != 3 {
		t.Errorf("available after booking = %v, want 3", event["availableTickets"])
	}

	var tickets []map[string]any
	do(t, buyer, "GET", "/me/tickets", nil, http.StatusOK, &tickets)
	if len(tickets) != 1 || tickets[0]["eventName"] != newEvent["eventName"] {
		t.Errorf("/me/tickets = %v", tickets)
	}
	ticketID := ticket["id"].(string)
	do(t, organizer, "DELETE", "/tickets/"+ticketID, nil, http.StatusNotFound, nil)
	do(t, buyer, "DELETE", "/tickets/"+ticketID, nil, http.StatusNoContent, nil)
	do(t, buyer, "DELETE", "/tickets/"+ticketID, nil, http.StatusConflict, nil)
	do(t, buyer, "GET", "/events/"+id, nil, http.StatusOK, &event)
	if event["availableTickets"].(float64) != 5 {
		t.Errorf("available after cancel = %v, want 5", event["availableTickets"])
	}

	// The browse page renders the real price and category.
	resp, err := buyer.Get(srv.URL + "/events-partial?eventName=" + newEvent["eventName"].(string)[4:])
	if err != nil {
		t.Fatal(err)
	}
	page, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(page), "$10.00") || !strings.Contains(string(page), `data-theme="tech"`) {
		t.Errorf("events partial missing real price/category:\n%s", page)
	}
	do(t, buyer, "GET", "/dashboard", nil, http.StatusOK, nil)
	do(t, buyer, "GET", "/", nil, http.StatusOK, nil)

	// /events is a page for browsers and JSON for everyone else.
	for accept, want := range map[string]string{"text/html": "<!doctype html>", "*/*": "["} {
		req, _ := http.NewRequest("GET", srv.URL+"/events", nil)
		req.Header.Set("Accept", accept)
		resp, err := buyer.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if !strings.HasPrefix(strings.TrimSpace(string(body)), want) {
			t.Errorf("GET /events with Accept %s: got %.60q, want prefix %q", accept, body, want)
		}
	}

	newEvent["totalCapacity"] = 8
	do(t, organizer, "PUT", "/events/"+id, newEvent, http.StatusOK, &event)
	if event["availableTickets"].(float64) != 8 {
		t.Errorf("available after capacity change = %v, want 8", event["availableTickets"])
	}
	do(t, organizer, "DELETE", "/events/"+id, nil, http.StatusNoContent, nil)
	do(t, organizer, "GET", "/events/"+id, nil, http.StatusNotFound, nil)

	do(t, buyer, "POST", "/logout", nil, http.StatusNoContent, nil)
	do(t, buyer, "GET", "/me", nil, http.StatusUnauthorized, nil)
}

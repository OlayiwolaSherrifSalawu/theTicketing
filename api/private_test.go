package api

import (
	"context"
	"database/sql"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	accounts "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/accounts/domain"
	ticketing "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/ticketing/domain"
	"github.com/google/uuid"
)

// TestPrivateEvents checks every way in to a private event: listings, page,
// API and booking, for a stranger, an invited guest and a ticket holder.
func TestPrivateEvents(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() }) // registered first, so it runs after the row cleanups
	MigrationsSource = "file://../database"
	if err := RunDBMigration(db); err != nil {
		t.Fatal(err)
	}
	app, err := NewApplication(db, testSecret)
	if err != nil {
		t.Fatal(err)
	}
	var logs strings.Builder
	app.InfoLogger.SetOutput(&logs)
	router := app.routers()
	ctx := context.Background()

	newUser := func() string {
		id := uuid.NewString()
		u := &accounts.User{ID: id, UserName: "p-" + id[:8], EmailAddress: id + "@example.com", CreatedAt: time.Now(), PasswordHash: accounts.LockedPassword}
		if err := app.Accounts.Users.Add(ctx, u); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Exec("DELETE FROM users WHERE id = $1", id) })
		return id
	}
	host, guest, stranger := newUser(), newUser(), newUser()
	name := "Secret " + uuid.NewString()[:8]
	e := &ticketing.Event{EventName: name, Location: "Yaba", StartTime: time.Now().Add(48 * time.Hour), TotalCapacity: 10,
		AvailableTickets: 10, Category: "Tech", TicketsTypes: "FREE", OrganizerId: &host,
		Visibility: ticketing.Private, StreamURL: "https://stream.example/live"}
	if err := app.Ticketing.Events.Add(ctx, e); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Exec("DELETE FROM events WHERE id = $1", e.Id) })

	// call sends a request as a user ("" for a guest) and returns the reply.
	call := func(user, method, path, accept, body string) (int, string) {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Accept", accept)
		if strings.HasPrefix(body, "{") {
			req.Header.Set("Content-Type", "application/json")
		} else {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		if user != "" {
			token, _ := app.Accounts.Tokens.Issue(user)
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		b, _ := io.ReadAll(rec.Body)
		return rec.Code, string(b)
	}
	const html, js = "text/html", "application/json"
	page, apiPath := "/event/"+e.Id, "/events/"+e.Id
	invite := "?invite=" + e.InviteToken

	for _, path := range []string{"/events?eventName=" + url.QueryEscape(name), "/events-partial?eventName=" + url.QueryEscape(name)} {
		if _, body := call(host, "GET", path, js, ""); strings.Contains(body, e.Id) {
			t.Errorf("%s lists a private event", path)
		}
	}

	checks := []struct {
		who, user, method, path, accept, body string
		want                                  int
	}{
		{"guest without link", "", "GET", page, html, "", 404},
		{"stranger", stranger, "GET", page, html, "", 404},
		{"stranger, API", stranger, "GET", apiPath, js, "", 404},
		{"stranger, wrong token", stranger, "GET", page + "?invite=nope", html, "", 404},
		{"stranger, total", stranger, "GET", page + "/total?quantity=1", html, "", 404},
		{"stranger books", stranger, "POST", page + "/book", html, "quantity=1", 404},
		{"stranger books by API", stranger, "POST", apiPath + "/tickets", js, `{"quantity":1}`, 404},
		{"stranger resets link", stranger, "POST", page + "/invite/reset" + invite, html, "", 404},
		{"organizer", host, "GET", page, html, "", 200},
		{"guest with link", "", "GET", page + invite, html, "", 200},
		{"guest books with link", guest, "POST", page + "/book" + invite, html, "quantity=2", 200},
		{"ticket holder without link", guest, "GET", page, html, "", 200},
	}
	for _, c := range checks {
		if got, body := call(c.user, c.method, c.path, c.accept, c.body); got != c.want {
			t.Errorf("%s: %s %s = %d, want %d\n%.200s", c.who, c.method, c.path, got, c.want, body)
		}
	}

	_, hostPage := call(host, "GET", page, html, "")
	if !strings.Contains(hostPage, e.InviteToken) || !strings.Contains(hostPage, "https://stream.example/live") {
		t.Error("the organizer's page should show the invite and livestream links")
	}
	if _, body := call(guest, "GET", page, html, ""); strings.Contains(body, e.InviteToken) {
		t.Error("a ticket holder's page leaks the invite link")
	}
	if _, body := call(guest, "GET", apiPath, js, ""); strings.Contains(body, e.InviteToken) || !strings.Contains(body, name) {
		t.Errorf("ticket holder's API view is wrong: %s", body)
	}
	if _, body := call("", "GET", page+invite, html, ""); !strings.Contains(body, "/login?next="+url.QueryEscape(page+invite)) {
		t.Error("logging in from an invite link should come back to it")
	}

	// An update that doesn't mention visibility must not publish the event.
	e2 := *e
	e2.Visibility = ""
	if got, err := app.Ticketing.Events.Update(ctx, &e2, host); err != nil || !got.IsPrivate() {
		t.Errorf("update without visibility: %+v, %v", got, err)
	}

	if got, _ := call(host, "POST", page+"/invite/reset", html, ""); got != http.StatusOK {
		t.Errorf("reset = %d", got)
	}
	if got, _ := call(stranger, "GET", page+invite, html, ""); got != 404 {
		t.Errorf("old link after reset = %d, want 404", got)
	}
	if strings.Contains(logs.String(), e.InviteToken) {
		t.Error("the invite token was written to the request log")
	}
}

func TestWhenWindow(t *testing.T) {
	lagos := time.FixedZone("WAT", 3600)
	at := func(d, h int) time.Time { return time.Date(2026, 12, d, h, 0, 0, 0, lagos) }
	for _, c := range []struct {
		when          string
		now, from, to time.Time
	}{
		{"today", at(24, 10), at(24, 10), at(25, 0)},
		{"weekend", at(24, 10), at(25, 17), at(28, 0)}, // Thursday
		{"weekend", at(27, 10), at(27, 10), at(28, 0)}, // Sunday
		{"weekend", at(21, 10), at(25, 17), at(28, 0)}, // Monday
		{"", at(24, 10), time.Time{}, time.Time{}},
	} {
		if from, to := whenWindow(c.when, c.now); !from.Equal(c.from) || !to.Equal(c.to) {
			t.Errorf("%s at %v = %v to %v", c.when, c.now, from, to)
		}
	}
}

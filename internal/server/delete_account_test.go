package server

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	accounts "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/accounts/domain"
	accountsdb "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/accounts/postgres"
	discovery "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/discovery/domain"
	ticketing "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/ticketing/domain"
	"github.com/google/uuid"
)

// TestDeleteAccount closes an account that has bookings, events, shared links
// and reports, and checks what goes, what stays, and who it affects.
func TestDeleteAccount(t *testing.T) {
	app, db := openApp(t)
	app.InfoLogger.SetOutput(io.Discard)
	app.ErroMessage.SetOutput(io.Discard)
	router := app.Routes()
	ctx := context.Background()
	const password = "password123"

	newUser := func() *accounts.User {
		id := uuid.NewString()
		u, err := app.Accounts.SignUp(ctx, accounts.SignUp{UserName: "d-" + id[:12], EmailAddress: id + "@example.com", Password: password})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Exec("DELETE FROM users WHERE id = $1", u.ID) })
		return u
	}
	newEvent := func(owner *accounts.User) *ticketing.Event {
		e := &ticketing.Event{EventName: "D " + uuid.NewString(), Location: "Lagos", StartTime: time.Now().Add(48 * time.Hour),
			TotalCapacity: 10, AvailableTickets: 10, Category: "Tech", TicketsTypes: "GA", OrganizerId: &owner.ID}
		if err := app.Ticketing.Events.Add(ctx, e); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Exec("DELETE FROM events WHERE id = $1", e.Id) })
		return e
	}
	book := func(e *ticketing.Event, u *accounts.User, n int) string {
		ticket, err := app.Ticketing.Bookings.Book(ctx, e.Id, u.ID, n)
		if err != nil {
			t.Fatal(err)
		}
		return ticket.Id
	}
	share := func(u *accounts.User) string {
		link := "https://example.com/" + uuid.NewString()
		starts := time.Now().AddDate(0, 0, 5)
		if err := app.Discovery.Links.Add(ctx, u.ID, discovery.Event{URL: link, Source: "example.com", City: "lagos", Title: "T", StartsAt: starts, EndsAt: starts}); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Exec("DELETE FROM link_reports WHERE url = $1", link) })
		return link
	}
	count := func(query string, args ...any) (n int) {
		t.Helper()
		if err := db.QueryRow("SELECT count(*) FROM "+query, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	seats := func(e *ticketing.Event) int {
		got, err := app.Ticketing.Events.ByID(ctx, e.Id)
		if err != nil {
			t.Fatal(err)
		}
		return got.AvailableTickets
	}
	call := func(u *accounts.User, method, path, body string) *httptest.ResponseRecorder {
		token, _ := app.Accounts.Tokens.Issue(u.ID)
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Accept", "text/html")
		req.AddCookie(&http.Cookie{Name: "access", Value: token})
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}
	expect := func(what string, got, want any) {
		t.Helper()
		if got != want {
			t.Errorf("%s = %v, want %v", what, got, want)
		}
	}

	leaver, other := newUser(), newUser()
	mine, theirs, past := newEvent(leaver), newEvent(other), newEvent(other)
	book(mine, other, 4)
	book(theirs, leaver, 2)
	book(theirs, leaver, 3)
	book(theirs, other, 1)
	if err := app.Ticketing.CancelTicket(ctx, book(theirs, leaver, 2), leaver.ID); err != nil {
		t.Fatal(err)
	}
	book(past, leaver, 2)
	if _, err := db.Exec("UPDATE events SET start_time = now() - interval '1 day' WHERE id = $1", past.Id); err != nil {
		t.Fatal(err)
	}
	leaverLink, otherLink := share(leaver), share(other)
	if err := app.Discovery.Links.Report(ctx, leaver.ID, otherLink, discovery.ReportReasons[0]); err != nil {
		t.Fatal(err)
	}
	expect("seats before", seats(theirs), 4)

	page := call(leaver, "GET", "/account", "")
	if body := page.Body.String(); page.Code != 200 || !strings.Contains(body, leaver.EmailAddress) || !strings.Contains(body, "1 upcoming event with 4 tickets booked") {
		t.Errorf("account page = %d\n%s", page.Code, body)
	}

	untouched := func(when string) {
		t.Helper()
		expect("account "+when, count("users WHERE id = $1", leaver.ID), 1)
		expect("bookings "+when, count("tickets WHERE user_id = $1", leaver.ID), 4)
		expect("seats "+when, seats(theirs), 4)
	}
	wrong := call(leaver, "POST", "/account/delete", `{"password":"password124"}`)
	if wrong.Code != 401 || !strings.Contains(wrong.Body.String(), "Incorrect password.") || len(wrong.Result().Cookies()) != 0 {
		t.Errorf("wrong password = %d %s", wrong.Code, wrong.Body)
	}
	untouched("after a wrong password")

	// A failure part way through must undo the parts already done.
	users := app.Accounts.Users.(*accountsdb.Users)
	remove := users.BeforeDelete
	users.BeforeDelete = func(ctx context.Context, tx *sql.Tx, id string) error {
		return errors.Join(remove(ctx, tx, id), errors.New("lost the connection"))
	}
	failed := call(leaver, "POST", "/account/delete", `{"password":"`+password+`"}`)
	if failed.Code != 500 || failed.Header().Get("X-Form-Error") == "" || !strings.Contains(failed.Body.String(), "your account was not deleted") {
		t.Errorf("failure = %d %s", failed.Code, failed.Body)
	}
	users.BeforeDelete = remove
	untouched("after a failure")

	done := call(leaver, "POST", "/account/delete", `{"password":"`+password+`"}`)
	expect("delete", done.Code, 200)
	expect("goes to", done.Header().Get("HX-Redirect"), "/?msg=account-deleted")
	if c := done.Result().Cookies(); len(c) != 1 || c[0].Name != "access" || c[0].MaxAge >= 0 {
		t.Errorf("login cookie = %v, want it cleared", c)
	}
	expect("account", count("users WHERE id = $1", leaver.ID), 0)
	expect("bookings", count("tickets WHERE user_id = $1", leaver.ID), 0)
	expect("their event, with its bookings", count("events e LEFT JOIN tickets t ON t.event_id = e.id WHERE e.id = $1", mine.Id), 0)
	expect("their link", count("discovered_events WHERE url = $1", leaverLink), 0)
	expect("their report", count("link_reports WHERE url = $1", otherLink), 0)
	expect("someone else's link", count("discovered_events WHERE url = $1", otherLink), 1)
	expect("someone else's booking", count("tickets WHERE event_id = $1", theirs.Id), 1)
	expect("seats back on sale", seats(theirs), 9)
	expect("seats at a past event", seats(past), 8)

	// Another device that is still logged in is sent to log in, and can.
	stale := call(leaver, "GET", "/my/tickets", "")
	expect("old login", stale.Code, http.StatusSeeOther)
	expect("login page with the old login", call(leaver, "GET", "/login", "").Code, 200)
	expect("sign-up page with the old login", call(leaver, "GET", "/signup", "").Code, 200)
	expect("landing page", strings.Contains(call(leaver, "GET", "/?msg=account-deleted", "").Body.String(), "Your account has been deleted."), true)
	if _, err := app.Accounts.LogIn(ctx, leaver.EmailAddress, password); !errors.Is(err, accounts.ErrBadCredentials) {
		t.Errorf("log in after deleting: %v", err)
	}

	// The API, and the moderator.
	expect("API with a wrong password", call(other, "DELETE", "/me", `{"password":"x"}`).Code, 401)
	expect("API without a body", call(other, "DELETE", "/me", "").Code, 400)
	app.Accounts.Moderator = accounts.NewModerator(other.EmailAddress)
	expect("moderator through the API", call(other, "DELETE", "/me", `{"password":"`+password+`"}`).Code, 409)
	if body := call(other, "GET", "/account", "").Body.String(); !strings.Contains(body, "can't be deleted") || strings.Contains(body, "/account/delete") {
		t.Error("the moderator is offered a delete button")
	}
	app.Accounts.Moderator = accounts.Moderator{}
	expect("API", call(other, "DELETE", "/me", `{"password":"`+password+`"}`).Code, 204)
	expect("account deleted through the API", count("users WHERE id = $1", other.ID), 0)
}

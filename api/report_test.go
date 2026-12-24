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

	"github.com/OlayiwolaSherrifSalawu/theTicketing.git/pkg/discover"
	"github.com/OlayiwolaSherrifSalawu/theTicketing.git/pkg/model"
	"github.com/google/uuid"
)

func TestIsAdmin(t *testing.T) {
	app := &Application{}
	if app.isAdmin(&model.User{}) || app.isAdmin(nil) {
		t.Error("with no AdminEmail set, nobody is the moderator")
	}
	app.AdminEmail = "boss@example.com"
	if !app.isAdmin(&model.User{EmailAddress: "boss@example.com"}) || app.isAdmin(&model.User{EmailAddress: "ada@example.com"}) {
		t.Error("only the AdminEmail account is the moderator")
	}
}

// TestReportLink takes a shared link through being reported, hidden, kept,
// reported again and removed.
func TestReportLink(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	MigrationsSource = "file://../database"
	if err := RunDBMigration(db); err != nil {
		t.Fatal(err)
	}
	app, err := NewApplication(db, testSecret)
	if err != nil {
		t.Fatal(err)
	}
	app.InfoLogger.SetOutput(io.Discard)
	router := app.routers()
	ctx := context.Background()

	newUser := func() string {
		id := uuid.NewString()
		u := &model.User{ID: id, UserName: "r-" + id[:8], EmailAddress: id + "@example.com", TimeStamp: time.Now(), HashPassword: "!"}
		if err := app.TheTicket.Insert(ctx, u); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Exec("DELETE FROM users WHERE id = $1", id) })
		return id
	}
	sharer, boss := newUser(), newUser()
	app.AdminEmail = boss + "@example.com"
	members := []string{newUser(), newUser(), newUser()}

	call := func(user, method, path string, form url.Values) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Accept", "text/html")
		if user != "" {
			token, _ := app.generateToken(user)
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}
	id := uuid.NewString()
	link := "https://example.com/" + id
	t.Cleanup(func() {
		db.Exec("DELETE FROM blocked_links WHERE url = $1", link)
		db.Exec("DELETE FROM link_reports WHERE url = $1", link)
	})
	target := url.Values{"url": {link}}
	share := func() int {
		return call(sharer, "POST", "/discover/add", url.Values{"url": {link}, "title": {"Quiz " + id}, "place": {"Asaba"},
			"category": {"Shows"}, "date": {time.Now().AddDate(0, 0, 5).Format(time.DateOnly)}}).Code
	}
	report := func(user string) int {
		return call(user, "POST", "/discover/report", url.Values{"url": {link}, "reason": {reportReasons[0]}}).Code
	}
	visible := func() bool {
		p, _ := discover.FindPlace("Asaba")
		events, err := app.Discover.Store.Search(ctx, discover.Query{Lat: p.Lat, Lng: p.Lng, RadiusKm: 5, Text: id, Limit: 5})
		if err != nil {
			t.Fatal(err)
		}
		return len(events) == 1
	}
	expect := func(what string, got, want any) {
		t.Helper()
		if got != want {
			t.Errorf("%s = %v, want %v", what, got, want)
		}
	}

	expect("share", share(), 200)
	expect("guest opens report page", call("", "GET", "/discover/report?url="+url.QueryEscape(link), nil).Code, http.StatusSeeOther)
	expect("report page", call(members[0], "GET", "/discover/report?url="+url.QueryEscape(link), nil).Code, 200)
	expect("report page for an unknown link", call(members[0], "GET", "/discover/report?url=https://example.com/none", nil).Code, 404)
	expect("made-up reason", call(members[0], "POST", "/discover/report", url.Values{"url": {link}, "reason": {"because"}}).Code, 422)

	for range 4 { // the same person again and again counts once
		expect("report", report(members[0]), 200)
	}
	report(members[1])
	expect("visible after two reporters", visible(), true)
	report(members[2])
	expect("visible after three reporters", visible(), false)
	if body := call(sharer, "GET", "/discover/add", nil).Body.String(); !strings.Contains(body, "Hidden while we check") {
		t.Error("the member isn't told their link is hidden")
	}

	// Taking it down and putting it back doesn't shake the reports off.
	call(sharer, "POST", "/discover/add/remove", target)
	expect("share again", share(), 200)
	expect("visible after re-adding", visible(), false)

	for _, path := range []string{"/admin/links/keep", "/admin/links/remove"} {
		expect("member posts "+path, call(sharer, "POST", path, target).Code, 404)
		expect("guest posts "+path, call("", "POST", path, target).Code, 401)
	}
	expect("member opens the review page", call(sharer, "GET", "/admin/links", nil).Code, 404)
	page := call(boss, "GET", "/admin/links", nil)
	if body := page.Body.String(); page.Code != 200 || !strings.Contains(body, link) || !strings.Contains(body, "3 reports: "+reportReasons[0]+". Hidden") {
		t.Errorf("review page = %d", page.Code)
	}

	expect("keep", call(boss, "POST", "/admin/links/keep", target).Code, 200)
	expect("visible after keeping", visible(), true)
	for _, m := range members {
		report(m)
	}
	expect("visible when reported after a review", visible(), true)

	expect("remove", call(boss, "POST", "/admin/links/remove", target).Code, 200)
	expect("visible after removal", visible(), false)
	expect("share a removed link", share(), 422)
	expect("remove twice", call(boss, "POST", "/admin/links/remove", target).Code, 404)
}

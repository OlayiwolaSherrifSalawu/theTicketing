package api

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	accounts "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/accounts/domain"
	"github.com/OlayiwolaSherrifSalawu/theTicketing.git/pkg/discover"
	"github.com/google/uuid"
)

func TestLinkFormToEvent(t *testing.T) {
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	good := linkFormValues{URL: "https://example.com/e", Title: "Jazz", Place: "Yaba", Date: "2026-12-30", Time: "19:00", Category: "Music", Price: "free",
		ImageURL: "javascript:alert(1)"}
	e, verr := good.toEvent(now)
	if verr != nil {
		t.Fatal(verr)
	}
	// 19:00 in Lagos is 18:00 UTC.
	if want := time.Date(2026, 12, 30, 18, 0, 0, 0, time.UTC); !e.StartsAt.Equal(want) || !e.HasTime {
		t.Errorf("starts %v, want %v", e.StartsAt.UTC(), want)
	}
	if e.City != "lagos" || e.Address != "Yaba, Lagos" || e.Source != "example.com" || e.IsFree == nil || !*e.IsFree || e.ImageURL != "" {
		t.Errorf("event = %+v", e)
	}

	today := good
	today.Date, today.Time = "2026-12-24", ""
	if _, verr := today.toEvent(now); verr != nil {
		t.Errorf("an event today with no time is still on: %v", verr)
	}
	for field, change := range map[string]func(*linkFormValues){
		"url":      func(v *linkFormValues) { v.URL = "https://10.0.0.1/" },
		"title":    func(v *linkFormValues) { v.Title = "" },
		"place":    func(v *linkFormValues) { v.Place = "Atlantis" },
		"date":     func(v *linkFormValues) { v.Date = "2026-12-20" },
		"time":     func(v *linkFormValues) { v.Time = "7pm" },
		"endDate":  func(v *linkFormValues) { v.EndDate = "2026-12-29" },
		"category": func(v *linkFormValues) { v.Category = "Nope" },
	} {
		v := good
		change(&v)
		if _, verr := v.toEvent(now); verr == nil || verr.Field != field {
			t.Errorf("%s: got %v", field, verr)
		}
	}
}

// TestShareLink follows a shared link from the form to Near you and back out.
func TestShareLink(t *testing.T) {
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
		u := &accounts.User{ID: id, UserName: "l-" + id[:8], EmailAddress: id + "@example.com", CreatedAt: time.Now(), PasswordHash: accounts.LockedPassword}
		if err := app.Accounts.Users.Add(ctx, u); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Exec("DELETE FROM users WHERE id = $1", id) }) // takes their links along
		return id
	}
	ada, bola := newUser(), newUser()
	post := func(user, path string, form url.Values) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("HX-Request", "true")
		if user != "" {
			token, _ := app.Accounts.Tokens.Issue(user)
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}
	page := func(user string) string {
		req := httptest.NewRequest(http.MethodGet, "/discover/add", nil)
		token, _ := app.Accounts.Tokens.Issue(user)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec.Body.String()
	}
	id := uuid.NewString()
	link := "https://example.com/" + id
	form := url.Values{"url": {link + "?utm_source=ig"}, "title": {"Quiz " + id}, "place": {"Asaba"}, "category": {"Shows"},
		"date": {time.Now().AddDate(0, 0, 5).Format(time.DateOnly)}}
	// Searched from Onitsha, across the river: a different city.
	nearby := func() []discover.Event {
		p, _ := discover.FindPlace("Onitsha")
		events, err := app.Discover.Store.Search(ctx, discover.Query{Lat: p.Lat, Lng: p.Lng, RadiusKm: 25, Text: id, Limit: 5})
		if err != nil {
			t.Fatal(err)
		}
		return events
	}

	if rec := post("", "/discover/add", form); rec.Code != http.StatusUnauthorized {
		t.Errorf("guest = %d", rec.Code)
	}
	if rec := post(ada, "/discover/add/details", url.Values{"url": {"https://169.254.169.254/"}}); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("private address = %d", rec.Code)
	}
	if rec := post(ada, "/discover/add/details", url.Values{"url": {"https://instagram.com/p/" + id}}); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "fill them in") {
		t.Errorf("unreadable page = %d %s", rec.Code, rec.Body)
	}
	if rec := post(ada, "/discover/add", form); rec.Header().Get("HX-Redirect") == "" {
		t.Fatalf("share = %d %s", rec.Code, rec.Body)
	}
	if got := nearby(); len(got) != 1 || got[0].URL != link || !got[0].Shared {
		t.Errorf("search = %+v", got)
	}
	if rec := post(bola, "/discover/add", form); rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "already on Near you") {
		t.Errorf("duplicate = %d", rec.Code)
	}
	if !strings.Contains(page(ada), link) || strings.Contains(page(bola), link) {
		t.Error("the list should show a member their own links only")
	}
	if rec := post(bola, "/discover/add/remove", url.Values{"url": {link}}); rec.Code != http.StatusNotFound || len(nearby()) != 1 {
		t.Errorf("someone else removed it: %d", rec.Code)
	}
	if rec := post(ada, "/discover/add/remove", url.Values{"url": {link}}); rec.Code != http.StatusOK || len(nearby()) != 0 {
		t.Errorf("remove = %d", rec.Code)
	}

	last := 0
	for i := range 11 {
		form.Set("url", fmt.Sprintf("%s/%d", link, i))
		last = post(ada, "/discover/add", form).Code
		if i == 9 && last != http.StatusOK {
			t.Errorf("tenth link = %d", last)
		}
	}
	if last != http.StatusUnprocessableEntity {
		t.Errorf("eleventh link = %d, want the daily limit", last)
	}
}

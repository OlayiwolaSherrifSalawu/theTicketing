package postgres_test

import (
	"context"
	"database/sql"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/OlayiwolaSherrifSalawu/theTicketing.git/api"
	"github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/discovery/app"
	discovery "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/discovery/domain"
	"github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/discovery/postgres"
	"github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/discovery/sites"
	"github.com/google/uuid"
)

// TestRefreshAndSearch runs a fetch against a fake site, under a city key of
// its own so it never touches real listings.
func TestRefreshAndSearch(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	api.MigrationsSource = "file://../../../database"
	if err := api.RunDBMigration(db); err != nil {
		t.Fatal(err)
	}
	clear := func() {
		db.Exec("DELETE FROM discovered_events WHERE city = 'test-city'")
		db.Exec("DELETE FROM discovery_runs WHERE city = 'test-city'")
	}
	clear()
	t.Cleanup(clear)

	day := time.Now().AddDate(0, 0, 3).Format("2006-01-02")
	item := func(name, lat, lng string) string {
		return `{"@type":"Event","name":"` + name + `","startDate":"` + day + `","url":"https://test-city.test/` + name + `",
			"location":{"address":{"addressCountry":"NG"},"geo":{"latitude":` + lat + `,"longitude":` + lng + `}}}`
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/free--events/") {
			io.WriteString(w, `<script type="application/ld+json">[`+item("near", "6.51", "3.37")+`]</script>`)
			return
		}
		io.WriteString(w, `<script type="application/ld+json">[`+item("near", "6.51", "3.37")+","+item("far", "6.43", "3.60")+`]</script>`)
	}))
	defer srv.Close()

	city := &discovery.City{Key: "test-city", Name: "Test", Country: "NG", Eventbrite: "x", Zone: time.UTC}
	svc := &app.Service{Listings: &postgres.Listings{DB: db}, Links: &postgres.Links{DB: db}, Log: log.New(io.Discard, "", 0),
		Finder: &sites.Fetcher{Client: srv.Client(), Eventbrite: srv.URL}}
	ctx := context.Background()
	if st, err := svc.Refresh(ctx, city); err != nil || !st.Loading {
		t.Fatalf("first refresh = %+v, %v; want loading", st, err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		st, err := svc.Refresh(ctx, city)
		if err != nil {
			t.Fatal(err)
		}
		if !st.Loading {
			if st.Failed {
				t.Fatal("fetch failed")
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("still loading")
		}
		time.Sleep(20 * time.Millisecond)
	}

	yaba := discovery.Query{Lat: 6.5095, Lng: 3.3711, RadiusKm: 10, City: "test-city", Limit: 10}
	names := func(q discovery.Query) string {
		events, err := svc.Search(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, e := range events {
			out = append(out, e.Title)
		}
		return strings.Join(out, ",")
	}
	if got := names(yaba); got != "near" {
		t.Errorf("within 10 km = %q", got)
	}
	wide := yaba
	wide.RadiusKm = 50
	if got := names(wide); got != "near,far" {
		t.Errorf("within 50 km = %q", got)
	}
	free := true
	wide.Free = &free
	if got := names(wide); got != "near" {
		t.Errorf("free = %q", got)
	}
	wide.Free = nil
	wide.To = time.Now().Add(time.Hour)
	if got := names(wide); got != "" {
		t.Errorf("within the hour = %q", got)
	}
	wide.To, wide.Text = time.Time{}, "FA"
	if got := names(wide); got != "far" {
		t.Errorf("text search = %q", got)
	}

	// A link a member shared outlives a refresh that doesn't list it, and
	// doesn't count as having fetched the city.
	uid := uuid.NewString()
	if _, err := db.Exec("INSERT INTO users (id, username, email_address, password) VALUES ($1, $2, $3, '!')", uid, "s-"+uid[:8], uid+"@example.com"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Exec("DELETE FROM users WHERE id = $1", uid) })
	shared := discovery.Event{URL: "https://test-city.test/shared", Source: "test-city.test", City: "test-city", Title: "shared",
		Lat: 6.51, Lng: 3.37, StartsAt: time.Now().Add(time.Hour), EndsAt: time.Now().AddDate(0, 0, 9), Category: "Tech"}
	if err := svc.Links.Add(ctx, uid, shared); err != nil {
		t.Fatal(err)
	}
	db.Exec("UPDATE discovered_events SET seen_at = now() - interval '5 days' WHERE city = 'test-city'")
	db.Exec("UPDATE discovery_runs SET started_at = now() - interval '2 days' WHERE city = 'test-city'")
	if _, err := svc.Refresh(ctx, city); err != nil {
		t.Fatal(err)
	}
	for finished := false; !finished; time.Sleep(20 * time.Millisecond) {
		if err := db.QueryRow("SELECT finished_at IS NOT NULL FROM discovery_runs WHERE city = 'test-city'").Scan(&finished); err != nil {
			t.Fatal(err)
		}
	}
	if got := names(yaba); got != "shared,near" {
		t.Errorf("after a refresh = %q", got)
	}
	db.Exec("DELETE FROM discovered_events WHERE city = 'test-city' AND submitted_by IS NULL")
	db.Exec("DELETE FROM discovery_runs WHERE city = 'test-city'")
	if st, err := svc.Refresh(ctx, city); err != nil || !st.Loading {
		t.Errorf("a shared link alone = %+v, %v; want still loading", st, err)
	}
}

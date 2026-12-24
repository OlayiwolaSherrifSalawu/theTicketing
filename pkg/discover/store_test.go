package discover_test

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
	"github.com/OlayiwolaSherrifSalawu/theTicketing.git/pkg/discover"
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
	api.MigrationsSource = "file://../../database"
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

	city := &discover.City{Key: "test-city", Name: "Test", Country: "NG", Eventbrite: "x", Zone: time.UTC}
	svc := &discover.Service{Store: &discover.Store{DB: db}, Log: log.New(io.Discard, "", 0),
		Fetcher: &discover.Fetcher{Client: srv.Client(), Eventbrite: srv.URL}}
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

	yaba := discover.Query{Lat: 6.5095, Lng: 3.3711, RadiusKm: 10, City: "test-city", Limit: 10}
	names := func(q discover.Query) string {
		events, err := svc.Store.Search(ctx, q)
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
}

// Tests in this file need a database. They live in package data_test
// because they use api's migrations, and api imports data.
package data_test

import (
	"context"
	"database/sql"
	"math/rand/v2"
	"os"
	"testing"
	"time"

	"github.com/OlayiwolaSherrifSalawu/theTicketing.git/api"
	accountsdb "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/accounts/postgres"
	ticketingdb "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/ticketing/postgres"
	"github.com/OlayiwolaSherrifSalawu/theTicketing.git/pkg/data"
	"github.com/OlayiwolaSherrifSalawu/theTicketing.git/pkg/model"
)

// openTestDB connects to TEST_DATABASE_URL and migrates it, or skips.
func openTestDB(t *testing.T) *sql.DB {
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
	api.MigrationsSource = "file://../../database"
	if err := api.RunDBMigration(db); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestSaveDataIsIdempotent(t *testing.T) {
	db := openTestDB(t)

	externalID := 1_000_000 + rand.IntN(1_000_000)
	dataset := &model.Data{
		Artists: []model.Artists{{
			Name:         "Test Artist",
			Image:        "https://example.com/a.jpg",
			CreationDate: "2020",
			Members:      []string{"One", "Two"},
			ExternalId:   externalID,
			FirstAlbum:   "01-01-2021",
		}},
		Relations: []model.Relation{{
			Id:       externalID,
			JsonData: map[string][]string{"seattle-usa": {"*01-02-2030", "02-02-2030"}},
		}},
	}
	t.Cleanup(func() { db.Exec("DELETE FROM artist WHERE external_id = $1", externalID) })

	artists, events, err := data.SaveData(context.Background(), db, dataset)
	if err != nil {
		t.Fatal(err)
	}
	if artists != 1 || events != 2 {
		t.Fatalf("first run inserted %d artists, %d events; want 1, 2", artists, events)
	}

	var location string
	if err := db.QueryRow(`SELECT e.location FROM events e JOIN artist a ON a.artist_id = e.artist_id
		WHERE a.external_id = $1 LIMIT 1`, externalID).Scan(&location); err != nil {
		t.Fatal(err)
	}
	if location != "Seattle, USA" {
		t.Errorf("location = %q, want %q", location, "Seattle, USA")
	}

	artists, events, err = data.SaveData(context.Background(), db, dataset)
	if err != nil {
		t.Fatal(err)
	}
	if artists != 0 || events != 0 {
		t.Fatalf("second run inserted %d artists, %d events; want 0, 0", artists, events)
	}
}

func TestSeedDemoTopsUpUpcomingEvents(t *testing.T) {
	db := openTestDB(t)
	names := data.DemoEventNames()
	removeDemo := func() {
		db.Exec("DELETE FROM events WHERE organizer_id IN (SELECT id FROM users WHERE email_address = $1)", data.DemoOrganizerEmail)
		db.Exec("DELETE FROM users WHERE email_address = $1", data.DemoOrganizerEmail)
	}
	removeDemo()
	t.Cleanup(removeDemo)

	users := &accountsdb.Users{DB: db}
	events := &ticketingdb.Events{DB: db}
	ctx := context.Background()
	now := time.Now()

	if n, err := data.SeedDemo(ctx, users, events, now); err != nil || n != len(names) {
		t.Fatalf("first run published %d, %v; want %d", n, err, len(names))
	}
	if n, err := data.SeedDemo(ctx, users, events, now); err != nil || n != 0 {
		t.Fatalf("second run published %d, %v; want 0", n, err)
	}

	// Once a sample event has passed, the next run publishes a fresh copy.
	if _, err := db.Exec(`UPDATE events SET start_time = now() - interval '1 day'
		WHERE event_name = $1 AND organizer_id IN (SELECT id FROM users WHERE email_address = $2)`,
		names[0], data.DemoOrganizerEmail); err != nil {
		t.Fatal(err)
	}
	if n, err := data.SeedDemo(ctx, users, events, now); err != nil || n != 1 {
		t.Fatalf("after one event passed, published %d, %v; want 1", n, err)
	}

	var upcoming int
	db.QueryRow(`SELECT count(*) FROM events WHERE start_time > now()
		AND organizer_id IN (SELECT id FROM users WHERE email_address = $1)`, data.DemoOrganizerEmail).Scan(&upcoming)
	if upcoming != len(names) {
		t.Errorf("upcoming demo events = %d, want %d", upcoming, len(names))
	}
}

package postgres_test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	accounts "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/accounts/domain"
	accountsdb "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/accounts/postgres"
	"github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/database"
	ticketingapp "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/ticketing/app"
	ticketing "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/ticketing/domain"
	"github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/ticketing/postgres"
	"github.com/google/uuid"
)

type store struct {
	DB       *sql.DB
	events   ticketing.Events
	bookings ticketing.Bookings
}

// openStore connects to TEST_DATABASE_URL and migrates it, or skips.
func openStore(t *testing.T) store {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	db, err := sql.Open("postgres", url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := database.Migrate(db, "../../../database"); err != nil {
		t.Fatal(err)
	}
	return store{db, &postgres.Events{DB: db}, &postgres.Bookings{DB: db}}
}

func newUser(t *testing.T, s store) *accounts.User {
	t.Helper()
	id := uuid.NewString()
	u := &accounts.User{ID: id, UserName: "u-" + id[:8], EmailAddress: id + "@example.com", CreatedAt: time.Now(), PasswordHash: accounts.LockedPassword}
	if err := (&accountsdb.Users{DB: s.DB}).Add(context.Background(), u); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.DB.Exec("DELETE FROM users WHERE id = $1", id) })
	return u
}

func newEvent(t *testing.T, s store, owner *accounts.User, capacity, available int, start time.Time) *ticketing.Event {
	t.Helper()
	e := &ticketing.Event{
		EventName: "Test " + uuid.NewString()[:8], Location: "Lagos", StartTime: start,
		TotalCapacity: capacity, AvailableTickets: available, TicketsTypes: "GA",
		Category: "Music", PriceCents: 1500, OrganizerId: &owner.ID,
	}
	if err := s.events.Add(context.Background(), e); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.DB.Exec("DELETE FROM events WHERE id = $1", e.Id) })
	return e
}

func TestSampleEvents(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()
	owner := newUser(t, s)
	sample := &ticketing.Event{EventName: "Sample " + uuid.NewString(), Location: "Lagos", StartTime: time.Now().Add(time.Hour),
		TotalCapacity: 5, AvailableTickets: 5, Category: "Music", OrganizerId: &owner.ID, Sample: true}
	if err := s.events.Add(ctx, sample); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.DB.Exec("DELETE FROM events WHERE id = $1", sample.Id) })
	later := newEvent(t, s, owner, 5, 5, time.Now().Add(48*time.Hour))
	if _, err := s.DB.Exec("UPDATE events SET event_name = $2 WHERE id = $1", later.Id, sample.EventName); err != nil {
		t.Fatal(err)
	}

	all, err := s.events.List(ctx, ticketing.Filter{Name: sample.EventName})
	if err != nil || len(all) != 2 || all[0].Id != later.Id || !all[1].Sample {
		t.Errorf("all = %+v, %v; want the real event, then the sample", all, err)
	}
	onlyReal, err := s.events.List(ctx, ticketing.Filter{Name: sample.EventName, Real: true})
	if err != nil || len(onlyReal) != 1 || onlyReal[0].Sample {
		t.Errorf("real = %+v, %v", onlyReal, err)
	}
	service := ticketingapp.Service{Events: s.events, Bookings: s.bookings}
	if _, err := service.Book(ctx, sample.Id, ticketing.Viewer{UserID: owner.ID}, 1); !errors.Is(err, ticketing.ErrSample) {
		t.Errorf("booking a sample: %v", err)
	}
}

func TestEventOwnership(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()
	owner, other := newUser(t, s), newUser(t, s)
	e := newEvent(t, s, owner, 100, 100, time.Now().Add(24*time.Hour))

	got, err := s.events.ByID(ctx, e.Id)
	if err != nil || got.EventName != e.EventName || got.OrganizerId == nil || *got.OrganizerId != owner.ID {
		t.Fatalf("ByID = %+v, %v", got, err)
	}
	mine, err := s.events.ByOrganizer(ctx, owner.ID)
	if err != nil || len(mine) != 1 || mine[0].Id != e.Id {
		t.Errorf("ByOrganizer = %v, %v", mine, err)
	}

	edit := *e
	edit.EventName = "Renamed"
	if _, err := s.events.Update(ctx, &edit, other.ID); !errors.Is(err, ticketing.ErrForbidden) {
		t.Errorf("update by non-owner: %v", err)
	}
	missing := edit
	missing.Id = uuid.NewString()
	if _, err := s.events.Update(ctx, &missing, owner.ID); !errors.Is(err, ticketing.ErrNotFound) {
		t.Errorf("update missing: %v", err)
	}

	// Sell 30, then capacity changes must keep those 30 sold.
	for range 3 {
		if _, err := s.bookings.Book(ctx, e.Id, other.ID, 10); err != nil {
			t.Fatal(err)
		}
	}
	edit.TotalCapacity = 50
	updated, err := s.events.Update(ctx, &edit, owner.ID)
	if err != nil || updated.EventName != "Renamed" || updated.AvailableTickets != 20 {
		t.Errorf("update = %+v, %v; want renamed with 20 available", updated, err)
	}
	edit.TotalCapacity = 29
	if _, err := s.events.Update(ctx, &edit, owner.ID); !errors.Is(err, ticketing.ErrCapacityTooLow) {
		t.Errorf("capacity below sold: %v", err)
	}

	if err := s.events.Delete(ctx, e.Id, other.ID); !errors.Is(err, ticketing.ErrForbidden) {
		t.Errorf("delete by non-owner: %v", err)
	}
	if err := s.events.Delete(ctx, e.Id, owner.ID); err != nil {
		t.Errorf("delete: %v", err)
	}
	if _, err := s.events.ByID(ctx, e.Id); !errors.Is(err, ticketing.ErrNotFound) {
		t.Errorf("after delete: %v", err)
	}
}

func TestListFilters(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()
	owner := newUser(t, s)
	e := newEvent(t, s, owner, 10, 10, time.Now().Add(time.Hour))

	got, err := s.events.List(ctx, ticketing.Filter{Name: e.EventName[5:], Category: "music"})
	if err != nil || len(got) != 1 || got[0].Id != e.Id {
		t.Errorf("filtered = %v, %v", got, err)
	}
	got, err = s.events.List(ctx, ticketing.Filter{Name: e.EventName, Category: "Tech"})
	if err != nil || len(got) != 0 {
		t.Errorf("wrong category matched: %v, %v", got, err)
	}
	got, err = s.events.List(ctx, ticketing.Filter{Name: e.EventName, Offset: 1})
	if err != nil || len(got) != 0 {
		t.Errorf("offset past only result: %v, %v", got, err)
	}
}

func TestConcurrentBookingNeverOversells(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()
	owner := newUser(t, s)
	e := newEvent(t, s, owner, 10, 10, time.Now().Add(24*time.Hour))
	buyers := make([]*accounts.User, 20)
	for i := range buyers {
		buyers[i] = newUser(t, s)
	}

	var wg sync.WaitGroup
	var mu sync.Mutex
	booked, soldOut := 0, 0
	for _, b := range buyers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := s.bookings.Book(ctx, e.Id, b.ID, 1)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				booked++
			case errors.Is(err, ticketing.ErrSoldOut):
				soldOut++
			default:
				t.Errorf("unexpected error: %v", err)
			}
		}()
	}
	wg.Wait()

	if booked != 10 || soldOut != 10 {
		t.Errorf("booked %d, sold out %d; want 10 and 10", booked, soldOut)
	}
	got, err := s.events.ByID(ctx, e.Id)
	if err != nil || got.AvailableTickets != 0 {
		t.Errorf("available = %d, %v; want 0", got.AvailableTickets, err)
	}
}

func TestBookAndCancel(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()
	owner, buyer, stranger := newUser(t, s), newUser(t, s), newUser(t, s)
	e := newEvent(t, s, owner, 5, 5, time.Now().Add(24*time.Hour))

	ticket, err := s.bookings.Book(ctx, e.Id, buyer.ID, 3)
	if err != nil {
		t.Fatal(err)
	}
	if ticket.TotalCents != 4500 || ticket.Status != ticketing.Confirmed ||
		ticket.EventName != e.EventName || ticket.Location != e.Location || ticket.StartTime.Sub(e.StartTime).Abs() > time.Millisecond {
		t.Errorf("ticket = %+v", ticket)
	}
	if _, err := s.bookings.Book(ctx, e.Id, buyer.ID, 3); !errors.Is(err, ticketing.ErrSoldOut) {
		t.Errorf("over-book: %v", err)
	}
	if _, err := s.bookings.Book(ctx, uuid.NewString(), buyer.ID, 1); !errors.Is(err, ticketing.ErrNotFound) {
		t.Errorf("unknown event: %v", err)
	}

	mine, err := s.bookings.ByUser(ctx, buyer.ID)
	if err != nil || len(mine) != 1 || mine[0].EventName != e.EventName {
		t.Errorf("ByUser = %+v, %v", mine, err)
	}

	if err := s.bookings.Cancel(ctx, ticket.Id, stranger.ID); !errors.Is(err, ticketing.ErrNotFound) {
		t.Errorf("cancel by stranger: %v", err)
	}
	if err := s.bookings.Cancel(ctx, ticket.Id, buyer.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.bookings.Cancel(ctx, ticket.Id, buyer.ID); !errors.Is(err, ticketing.ErrAlreadyCancelled) {
		t.Errorf("double cancel: %v", err)
	}
	got, _ := s.events.ByID(ctx, e.Id)
	if got.AvailableTickets != 5 {
		t.Errorf("available after cancel = %d, want 5", got.AvailableTickets)
	}
}

func TestStartedEventsAreLocked(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()
	owner, buyer := newUser(t, s), newUser(t, s)
	e := newEvent(t, s, owner, 5, 5, time.Now().Add(24*time.Hour))
	ticket, err := s.bookings.Book(ctx, e.Id, buyer.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	s.DB.Exec("UPDATE events SET start_time = now() - interval '1 hour' WHERE id = $1", e.Id)

	if _, err := s.bookings.Book(ctx, e.Id, buyer.ID, 1); !errors.Is(err, ticketing.ErrEventStarted) {
		t.Errorf("book started event: %v", err)
	}
	if err := s.bookings.Cancel(ctx, ticket.Id, buyer.ID); !errors.Is(err, ticketing.ErrEventStarted) {
		t.Errorf("cancel started event: %v", err)
	}
	mine, _ := s.bookings.ByUser(ctx, buyer.ID)
	if len(mine) != 1 || mine[0].Status != ticketing.Confirmed {
		t.Errorf("failed cancel must roll back: %+v", mine)
	}
}

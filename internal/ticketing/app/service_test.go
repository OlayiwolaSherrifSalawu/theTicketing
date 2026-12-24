package app

import (
	"context"
	"errors"
	"testing"

	ticketing "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/ticketing/domain"
)

// one is an Events that holds a single event. Methods it doesn't define panic.
type one struct {
	ticketing.Events
	event ticketing.Event
}

func (o one) ByID(_ context.Context, id string) (*ticketing.Event, error) {
	if id != o.event.Id {
		return nil, ticketing.ErrNotFound
	}
	return &o.event, nil
}

// ledger is a Bookings that counts the seats each user holds.
type ledger struct {
	ticketing.Bookings
	seats map[string]int
}

func (l ledger) Book(_ context.Context, _, userID string, n int) (*ticketing.Ticket, error) {
	l.seats[userID] += n
	return &ticketing.Ticket{UserId: userID, Quantity: n}, nil
}

func (l ledger) HasTicket(_ context.Context, _, userID string) (bool, error) {
	return l.seats[userID] > 0, nil
}

func TestPrivateEventAccess(t *testing.T) {
	host := "host"
	book := ledger{seats: map[string]int{}}
	s := &Service{one{event: ticketing.Event{Id: "e", Visibility: ticketing.Private, OrganizerId: &host, InviteToken: "secret"}}, book}
	ctx := context.Background()
	guest, invited := ticketing.Viewer{UserID: "guest"}, ticketing.Viewer{UserID: "guest", Invite: "secret"}

	if _, err := s.Book(ctx, "e", guest, 1); !errors.Is(err, ticketing.ErrNotFound) || len(book.seats) != 0 {
		t.Errorf("booking without the link: %v, seats %v", err, book.seats)
	}
	for _, n := range []int{0, ticketing.MaxPerBooking + 1} {
		if _, err := s.Book(ctx, "e", invited, n); !errors.Is(err, ticketing.ErrBadQuantity) {
			t.Errorf("booking %d: %v", n, err)
		}
	}
	if _, err := s.Book(ctx, "e", invited, 2); err != nil || book.seats["guest"] != 2 {
		t.Errorf("booking with the link: %v, seats %v", err, book.seats)
	}
	if _, err := s.Event(ctx, "e", guest); err != nil {
		t.Errorf("a ticket holder needs no link: %v", err)
	}
	if _, err := s.Event(ctx, "e", ticketing.Viewer{}); !errors.Is(err, ticketing.ErrNotFound) {
		t.Errorf("guest: %v", err)
	}
}

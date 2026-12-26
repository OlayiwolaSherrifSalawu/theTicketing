package domain

import (
	"context"
	"time"
)

const (
	MinPerBooking = 1
	MaxPerBooking = 10
)

const (
	Confirmed = "confirmed"
	Cancelled = "cancelled"
)

// Ticket is one booking: a user holding Quantity seats for an event.
// EventName, StartTime, Location and Category are the event's, so a list of tickets
// needs no second lookup.
type Ticket struct {
	Id         string
	EventId    string
	UserId     string
	Quantity   int
	TotalCents int
	Status     string
	CreatedAt  time.Time
	EventName  string
	StartTime  time.Time
	Location   string
	Category   string
}

func (t *Ticket) IsCancelled() bool          { return t.Status == Cancelled }
func (t *Ticket) Started(now time.Time) bool { return !t.StartTime.After(now) }

// CheckQuantity returns ErrBadQuantity unless n seats may be booked at once.
func CheckQuantity(n int) error {
	if n < MinPerBooking || n > MaxPerBooking {
		return ErrBadQuantity
	}
	return nil
}

// Bookings stores tickets and keeps each event's seat count in step with
// them. An implementation must never sell the same seat twice, however many
// people book at once.
type Bookings interface {
	// Book takes seats on an event. It returns ErrNotFound, ErrSoldOut when
	// too few seats are left, or ErrEventStarted.
	Book(ctx context.Context, eventID, userID string, quantity int) (*Ticket, error)
	// Cancel gives the seats of one of the user's tickets back to the event.
	// It returns ErrNotFound for someone else's ticket, ErrAlreadyCancelled,
	// or ErrEventStarted.
	Cancel(ctx context.Context, ticketID, userID string) error
	// ByUser lists a user's tickets, newest first, cancelled ones included.
	ByUser(ctx context.Context, userID string) ([]*Ticket, error)
	// HasTicket reports whether the user holds a confirmed ticket.
	HasTicket(ctx context.Context, eventID, userID string) (bool, error)
}

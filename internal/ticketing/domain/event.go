// Package domain holds the rules about events and the seats booked on them:
// what makes a valid event, who may see it, and what can be booked. It knows
// nothing about HTTP or the database.
package domain

import (
	"context"
	"crypto/subtle"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	Public  = "public"
	Private = "private"
)

const (
	MaxPriceCents  = 10_000_000
	maxCapacity    = 1_000_000
	maxDescription = 5000
)

// Categories are the categories an event may be filed under.
var Categories = []string{"Music", "Gospel", "Shows", "Movies", "Food", "Tech", "Business", "Arts", "Sports"}

// Event is something people can book seats on.
type Event struct {
	Id               string
	ArtistId         *string
	Location         string
	StartTime        time.Time
	AvailableTickets int
	TicketsTypes     string
	EventName        string
	TotalCapacity    int
	OrganizerId      *string
	Description      string
	Category         string
	PriceCents       int
	ImageURL         string
	Visibility       string
	StreamURL        string
	// InviteToken unlocks a private event. Only its organizer may be shown it.
	InviteToken string
	// Sample events are made up, to show what the site does. Nobody can book them.
	Sample bool
}

// Viewer is whoever is looking at an event. UserID is empty for guests, and
// Invite is the token from the invite link they followed, if any.
type Viewer struct{ UserID, Invite string }

func (e *Event) IsPrivate() bool { return e.Visibility == Private }

func (e *Event) OrganizedBy(userID string) bool {
	return userID != "" && e.OrganizerId != nil && *e.OrganizerId == userID
}

// Invited reports whether v followed the event's current invite link.
func (e *Event) Invited(v Viewer) bool {
	return v.Invite != "" && subtle.ConstantTimeCompare([]byte(v.Invite), []byte(e.InviteToken)) == 1
}

// OpenTo reports whether v may see and book the event without already having
// a ticket: anyone for a public event, and only the organizer or someone with
// the invite link for a private one.
func (e *Event) OpenTo(v Viewer) bool {
	return !e.IsPrivate() || e.OrganizedBy(v.UserID) || e.Invited(v)
}

func (e *Event) Started(now time.Time) bool { return !e.StartTime.After(now) }
func (e *Event) SoldOut() bool              { return e.AvailableTickets <= 0 }
func (e *Event) Sold() int                  { return e.TotalCapacity - e.AvailableTickets }
func (e *Event) TotalCents(quantity int) int {
	return e.PriceCents * quantity
}

const (
	DefaultPageSize = 20
	MaxPageSize     = 100
)

// Filter narrows a listing of public events. Empty strings mean "no filter";
// Upcoming drops events that have already started. Limit <= 0 falls back to
// DefaultPageSize; it is capped at MaxPageSize.
type Filter struct {
	Name     string
	Location string
	Category string
	Upcoming bool
	Real     bool // leave sample events out
	Limit    int
	Offset   int
}

// Events stores events. Changes are only made for the event's organizer:
// they return ErrNotFound for an unknown event and ErrForbidden for someone
// else's.
type Events interface {
	// Add saves a new event and fills in its ID, visibility and invite token.
	Add(ctx context.Context, e *Event) error
	ByID(ctx context.Context, id string) (*Event, error)
	// List returns public events only, soonest first, with sample events
	// after all the real ones.
	List(ctx context.Context, f Filter) ([]*Event, error)
	ByOrganizer(ctx context.Context, organizerID string) ([]*Event, error)
	// Update overwrites the editable fields. Seats already sold stay sold, so
	// a capacity below that returns ErrCapacityTooLow. An empty Visibility
	// keeps the current one.
	Update(ctx context.Context, e *Event, organizerID string) (*Event, error)
	Delete(ctx context.Context, id, organizerID string) error
	// ResetInvite replaces the invite token, so the old link stops working.
	ResetInvite(ctx context.Context, id, organizerID string) (string, error)
}

// Details is what an organizer provides to create or change an event.
type Details struct {
	EventName        string
	Location         string
	StartTime        time.Time
	TotalCapacity    int
	AvailableTickets *int
	TicketsTypes     string
	Description      string
	Category         string
	PriceCents       int
	ImageURL         string
	Visibility       string
	StreamURL        string
}

// NewEvent checks the details and builds the event they describe, or returns
// an *InvalidError for the first problem found. AvailableTickets is optional
// and defaults to the full capacity; it is only honoured for new events, as
// updates work it out from the change in capacity.
func NewEvent(d Details, now time.Time) (*Event, error) {
	e := &Event{
		EventName:     strings.TrimSpace(d.EventName),
		Location:      strings.TrimSpace(d.Location),
		StartTime:     d.StartTime,
		TotalCapacity: d.TotalCapacity,
		TicketsTypes:  strings.TrimSpace(d.TicketsTypes),
		Description:   strings.TrimSpace(d.Description),
		Category:      strings.TrimSpace(d.Category),
		PriceCents:    d.PriceCents,
		ImageURL:      strings.TrimSpace(d.ImageURL),
		Visibility:    strings.ToLower(strings.TrimSpace(d.Visibility)),
		StreamURL:     strings.TrimSpace(d.StreamURL),
	}

	switch {
	case e.EventName == "" || utf8.RuneCountInString(e.EventName) > 255:
		return nil, &InvalidError{"eventName", "Event name is required (max 255 characters)."}
	case e.Location == "" || utf8.RuneCountInString(e.Location) > 255:
		return nil, &InvalidError{"location", "Location is required (max 255 characters)."}
	case e.StartTime.IsZero():
		return nil, &InvalidError{"date", "Start time is required."}
	case e.Started(now):
		return nil, &InvalidError{"date", "Start time must be in the future."}
	case e.TotalCapacity < 1 || e.TotalCapacity > maxCapacity:
		return nil, &InvalidError{"totalCapacity", "Capacity must be between 1 and 1,000,000."}
	case e.PriceCents < 0 || e.PriceCents > MaxPriceCents:
		return nil, &InvalidError{"priceCents", "Price must be between 0 and 100,000.00."}
	case utf8.RuneCountInString(e.TicketsTypes) > 255:
		return nil, &InvalidError{"ticketsTypes", "Ticket type must be at most 255 characters."}
	case utf8.RuneCountInString(e.Description) > maxDescription:
		return nil, &InvalidError{"description", "Description must be at most 5,000 characters."}
	}

	e.AvailableTickets = e.TotalCapacity
	if d.AvailableTickets != nil {
		if *d.AvailableTickets < 0 || *d.AvailableTickets > e.TotalCapacity {
			return nil, &InvalidError{"availableTickets", "Available tickets must be between 0 and the capacity."}
		}
		e.AvailableTickets = *d.AvailableTickets
	}

	if e.TicketsTypes == "" {
		if e.PriceCents == 0 {
			e.TicketsTypes = "FREE"
		} else {
			e.TicketsTypes = "General Admission"
		}
	}

	if e.Category == "" {
		e.Category = Categories[0]
	} else if i := slices.IndexFunc(Categories, func(c string) bool { return strings.EqualFold(c, e.Category) }); i >= 0 {
		e.Category = Categories[i]
	} else {
		return nil, &InvalidError{"category", "Category must be one of: " + strings.Join(Categories, ", ") + "."}
	}

	if e.ImageURL != "" && !isWebURL(e.ImageURL) {
		return nil, &InvalidError{"imageUrl", "Image URL must be an http(s) link."}
	}
	if e.StreamURL != "" && !isWebURL(e.StreamURL) {
		return nil, &InvalidError{"streamUrl", "Livestream link must start with http:// or https://."}
	}
	// Empty is allowed: public for a new event, unchanged for an update.
	if e.Visibility != "" && e.Visibility != Public && e.Visibility != Private {
		return nil, &InvalidError{"visibility", "Visibility must be public or private."}
	}
	return e, nil
}

func isWebURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

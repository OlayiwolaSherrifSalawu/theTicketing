// Package app holds what people can do with events and tickets: publish,
// find, change and book them.
package app

import (
	"context"
	"time"

	ticketing "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/ticketing/domain"
)

type Service struct {
	Events   ticketing.Events
	Bookings ticketing.Bookings
}

// Publish creates an event. Bad details give an *ticketing.InvalidError.
func (s *Service) Publish(ctx context.Context, organizerID string, d ticketing.Details) (*ticketing.Event, error) {
	e, err := ticketing.NewEvent(d, time.Now())
	if err != nil {
		return nil, err
	}
	e.OrganizerId = &organizerID
	if err := s.Events.Add(ctx, e); err != nil {
		return nil, err
	}
	return e, nil
}

// List returns public events that match the filter, soonest first, with
// sample events last.
func (s *Service) List(ctx context.Context, f ticketing.Filter) ([]*ticketing.Event, error) {
	return s.Events.List(ctx, f)
}

// Event returns an event that v may see: one open to them, or one they hold
// a ticket for. Anything else is ErrNotFound, so a private event's existence
// isn't revealed.
func (s *Service) Event(ctx context.Context, id string, v ticketing.Viewer) (*ticketing.Event, error) {
	e, err := s.Events.ByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if e.OpenTo(v) {
		return e, nil
	}
	if v.UserID != "" {
		holds, err := s.Bookings.HasTicket(ctx, id, v.UserID)
		if err != nil {
			return nil, err
		}
		if holds {
			return e, nil
		}
	}
	return nil, ticketing.ErrNotFound
}

// OrganizedBy lists the events a user organizes, private ones included.
func (s *Service) OrganizedBy(ctx context.Context, userID string) ([]*ticketing.Event, error) {
	return s.Events.ByOrganizer(ctx, userID)
}

// Update replaces the editable details of an event the user organizes. Bad
// details give an *ticketing.InvalidError.
func (s *Service) Update(ctx context.Context, id, organizerID string, d ticketing.Details) (*ticketing.Event, error) {
	e, err := ticketing.NewEvent(d, time.Now())
	if err != nil {
		return nil, err
	}
	e.Id = id
	return s.Events.Update(ctx, e, organizerID)
}

// Delete removes an event the user organizes, along with its tickets.
func (s *Service) Delete(ctx context.Context, id, organizerID string) error {
	return s.Events.Delete(ctx, id, organizerID)
}

// ResetInvite replaces an event's invite link. Existing bookings are kept.
func (s *Service) ResetInvite(ctx context.Context, id, organizerID string) error {
	_, err := s.Events.ResetInvite(ctx, id, organizerID)
	return err
}

// Book takes seats for v on an event they may see.
func (s *Service) Book(ctx context.Context, eventID string, v ticketing.Viewer, quantity int) (*ticketing.Ticket, error) {
	if err := ticketing.CheckQuantity(quantity); err != nil {
		return nil, err
	}
	e, err := s.Event(ctx, eventID, v)
	if err != nil {
		return nil, err
	}
	if e.Sample {
		return nil, ticketing.ErrSample
	}
	return s.Bookings.Book(ctx, eventID, v.UserID, quantity)
}

// Tickets lists a user's tickets, newest first, cancelled ones included.
func (s *Service) Tickets(ctx context.Context, userID string) ([]*ticketing.Ticket, error) {
	return s.Bookings.ByUser(ctx, userID)
}

// CancelTicket cancels one of the user's tickets and releases its seats.
func (s *Service) CancelTicket(ctx context.Context, ticketID, userID string) error {
	return s.Bookings.Cancel(ctx, ticketID, userID)
}

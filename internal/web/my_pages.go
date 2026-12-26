package web

import (
	"errors"
	"net/http"
	"time"

	ticketing "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/ticketing/domain"
	"github.com/google/uuid"
)

// My Events and My Tickets.

type myEventRow struct {
	Event   *ticketing.Event
	Card    EventCard
	Sold    int
	Started bool
}

func (a *Application) MyEventsPageHandler(w http.ResponseWriter, r *http.Request) {
	userID, _ := extractUserFromContext(r.Context())
	events, err := a.Ticketing.OrganizedBy(r.Context(), userID)
	if err != nil {
		a.serverError(w, err)
		return
	}
	now := time.Now()
	rows := make([]myEventRow, 0, len(events))
	for _, e := range events {
		rows = append(rows, myEventRow{
			Event:   e,
			Card:    buildEventCard(e),
			Sold:    e.Sold(),
			Started: e.Started(now),
		})
	}
	data := a.pageData(r, "events")
	data["Rows"] = rows
	a.render(w, http.StatusOK, "my_events.tmpl", data)
}

type ticketRow struct {
	Ticket    *ticketing.Ticket
	Cancelled bool
	Started   bool
	New       bool // just booked
	Error     string
}

func newTicketRow(t *ticketing.Ticket, errMsg string) ticketRow {
	return ticketRow{
		Ticket:    t,
		Cancelled: t.IsCancelled(),
		Started:   t.Started(time.Now()),
		Error:     errMsg,
	}
}

func (a *Application) MyTicketsPageHandler(w http.ResponseWriter, r *http.Request) {
	userID, _ := extractUserFromContext(r.Context())
	tickets, err := a.Ticketing.Tickets(r.Context(), userID)
	if err != nil {
		a.serverError(w, err)
		return
	}
	rows := make([]ticketRow, 0, len(tickets))
	for i, t := range tickets {
		row := newTicketRow(t, "")
		row.New = i == 0 && r.URL.Query().Get("msg") == "booked" // newest first
		rows = append(rows, row)
	}
	data := a.pageData(r, "tickets")
	data["Tickets"] = rows
	a.render(w, http.StatusOK, "my_tickets.tmpl", data)
}

// CancelTicketFormHandler cancels a booking and re-renders its row.
func (a *Application) CancelTicketFormHandler(w http.ResponseWriter, r *http.Request) {
	userID, _ := extractUserFromContext(r.Context())
	ticketID := r.PathValue("id")
	if _, err := uuid.Parse(ticketID); err != nil {
		a.notFound(w, r)
		return
	}
	status, msg := http.StatusOK, ""
	err := a.Ticketing.CancelTicket(r.Context(), ticketID, userID)
	switch {
	case err == nil:
	case errors.Is(err, ticketing.ErrEventStarted):
		status, msg = http.StatusUnprocessableEntity, "This event has started, so the booking can't be cancelled."
	case errors.Is(err, ticketing.ErrAlreadyCancelled):
		status = http.StatusConflict
	case errors.Is(err, ticketing.ErrNotFound):
		a.notFound(w, r)
		return
	default:
		a.serverError(w, err)
		return
	}

	tickets, err := a.Ticketing.Tickets(r.Context(), userID)
	if err != nil {
		a.serverError(w, err)
		return
	}
	for _, t := range tickets {
		if t.Id == ticketID {
			if err := a.Templates.RenderPartial(w, status, "my_tickets.tmpl", "ticket_row", newTicketRow(t, msg)); err != nil {
				a.serverError(w, err)
			}
			return
		}
	}
	a.notFound(w, r)
}

package web

import (
	"net/http"
	"time"
)

type bookingInput struct {
	Quantity int `json:"quantity"`
}

// ticketJSON is a ticket as the API sends it. Its fields match
// ticketing.Ticket so one converts to the other.
type ticketJSON struct {
	Id         string    `json:"id"`
	EventId    string    `json:"eventId"`
	UserId     string    `json:"userId"`
	Quantity   int       `json:"quantity"`
	TotalCents int       `json:"totalCents"`
	Status     string    `json:"status"`
	CreatedAt  time.Time `json:"createdAt"`
	EventName  string    `json:"eventName,omitempty"`
	StartTime  time.Time `json:"eventDate"`
	Location   string    `json:"location,omitempty"`
	Category   string    `json:"category,omitempty"`
}

// BookTicketsHandler books seats on the event in the path for the
// logged-in user. 201 with the ticket, 409 when sold out, 422 once the
// event has started, 404 for an unknown event.
func (a *Application) BookTicketsHandler(w http.ResponseWriter, r *http.Request) {
	userID, _ := extractUserFromContext(r.Context())
	eventID, ok := a.pathID(w, r)
	if !ok {
		return
	}
	var in bookingInput
	if err := decodeJSON(w, r, &in, authBodyLimit); err != nil {
		a.clientErrorJSON(w, http.StatusBadRequest, "", "Request body must be valid JSON.")
		return
	}
	ticket, err := a.Ticketing.Book(r.Context(), eventID, viewer(r, userID), in.Quantity)
	if err != nil {
		a.storeError(w, err)
		return
	}
	if err := writeJSON(w, http.StatusCreated, ticketJSON(*ticket)); err != nil {
		a.ErroMessage.Println(err)
	}
}

// MyTicketsHandler lists the logged-in user's bookings, cancelled ones
// included (check status).
func (a *Application) MyTicketsHandler(w http.ResponseWriter, r *http.Request) {
	userID, _ := extractUserFromContext(r.Context())
	tickets, err := a.Ticketing.Tickets(r.Context(), userID)
	if err != nil {
		a.serverError(w, err)
		return
	}
	out := make([]ticketJSON, 0, len(tickets))
	for _, t := range tickets {
		out = append(out, ticketJSON(*t))
	}
	if err := writeJSON(w, http.StatusOK, out); err != nil {
		a.ErroMessage.Println(err)
	}
}

// CancelTicketHandler cancels one of the caller's bookings and releases
// its seats. Someone else's ticket is reported as 404, not 403, so ticket
// IDs can't be probed.
func (a *Application) CancelTicketHandler(w http.ResponseWriter, r *http.Request) {
	userID, _ := extractUserFromContext(r.Context())
	ticketID, ok := a.pathID(w, r)
	if !ok {
		return
	}
	if err := a.Ticketing.CancelTicket(r.Context(), ticketID, userID); err != nil {
		a.storeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

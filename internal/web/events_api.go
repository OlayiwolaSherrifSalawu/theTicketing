package web

import (
	"net/http"
	"strconv"
	"time"

	ticketing "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/ticketing/domain"
	"github.com/google/uuid"
)

const eventBodyLimit = 64 << 10

// eventJSON is an event as the API sends it. Its fields match ticketing.Event
// so one converts to the other.
type eventJSON struct {
	Id               string    `json:"id"`
	ArtistId         *string   `json:"artistid,omitempty"`
	Location         string    `json:"location"`
	StartTime        time.Time `json:"date"`
	AvailableTickets int       `json:"availableTickets"`
	TicketsTypes     string    `json:"ticketsTypes"`
	EventName        string    `json:"eventName"`
	TotalCapacity    int       `json:"totalCapacity"`
	OrganizerId      *string   `json:"organizerId,omitempty"`
	Description      string    `json:"description"`
	Category         string    `json:"category"`
	PriceCents       int       `json:"priceCents"`
	ImageURL         string    `json:"imageUrl"`
	Visibility       string    `json:"visibility"`
	StreamURL        string    `json:"streamUrl"`
	InviteToken      string    `json:"inviteToken,omitempty"`
	Sample           bool      `json:"sample"` // made up, and can't be booked
}

// newEventJSON includes the invite token only when userID organizes the event.
func newEventJSON(e *ticketing.Event, userID string) eventJSON {
	out := eventJSON(*e)
	if !e.OrganizedBy(userID) {
		out.InviteToken = ""
	}
	return out
}

func newEventsJSON(events []*ticketing.Event, userID string) []eventJSON {
	out := make([]eventJSON, 0, len(events))
	for _, e := range events {
		out = append(out, newEventJSON(e, userID))
	}
	return out
}

// eventInput is the JSON body for creating or updating an event. JSON
// names match eventJSON so clients send the same shape they receive, and the
// fields match ticketing.Details so one converts to the other.
type eventInput struct {
	EventName        string    `json:"eventName"`
	Location         string    `json:"location"`
	StartTime        time.Time `json:"date"`
	TotalCapacity    int       `json:"totalCapacity"`
	AvailableTickets *int      `json:"availableTickets"`
	TicketsTypes     string    `json:"ticketsTypes"`
	Description      string    `json:"description"`
	Category         string    `json:"category"`
	PriceCents       int       `json:"priceCents"`
	ImageURL         string    `json:"imageUrl"`
	Visibility       string    `json:"visibility"`
	StreamURL        string    `json:"streamUrl"`
}

// CreateEvent publishes an event owned by the logged-in user.
func (a *Application) CreateEvent(w http.ResponseWriter, r *http.Request) {
	userID, _ := extractUserFromContext(r.Context())
	var in eventInput
	if err := decodeJSON(w, r, &in, eventBodyLimit); err != nil {
		a.clientErrorJSON(w, http.StatusBadRequest, "", "Request body must be valid JSON.")
		return
	}
	event, err := a.Ticketing.Publish(r.Context(), userID, ticketing.Details(in))
	if err != nil {
		a.storeError(w, err)
		return
	}
	if err := writeJSON(w, http.StatusCreated, newEventJSON(event, userID)); err != nil {
		a.ErroMessage.Println(err)
	}
}

// GetEvent lists events. Query params: eventName, location, category
// (filters), upcoming=true (hide started events), page (1-based) and
// limit (default 20, max 100).
func (a *Application) GetEvent(w http.ResponseWriter, r *http.Request) {
	filter, verr := eventFilters(r)
	if verr != nil {
		a.clientErrorJSON(w, http.StatusBadRequest, verr.Field, verr.Message)
		return
	}
	events, err := a.Ticketing.List(r.Context(), filter)
	if err != nil {
		a.serverError(w, err)
		return
	}
	if err := writeJSON(w, http.StatusOK, newEventsJSON(events, "")); err != nil {
		a.ErroMessage.Println(err)
	}
}

func (a *Application) GetEventByID(w http.ResponseWriter, r *http.Request) {
	id, ok := a.pathID(w, r)
	if !ok {
		return
	}
	userID := a.currentUserID(r)
	event, err := a.Ticketing.Event(r.Context(), id, viewer(r, userID))
	if err != nil {
		a.storeError(w, err)
		return
	}
	if err := writeJSON(w, http.StatusOK, newEventJSON(event, userID)); err != nil {
		a.ErroMessage.Println(err)
	}
}

// UpdateEvent replaces the editable fields of an event the caller owns.
func (a *Application) UpdateEvent(w http.ResponseWriter, r *http.Request) {
	userID, _ := extractUserFromContext(r.Context())
	id, ok := a.pathID(w, r)
	if !ok {
		return
	}
	var in eventInput
	if err := decodeJSON(w, r, &in, eventBodyLimit); err != nil {
		a.clientErrorJSON(w, http.StatusBadRequest, "", "Request body must be valid JSON.")
		return
	}
	updated, err := a.Ticketing.Update(r.Context(), id, userID, ticketing.Details(in))
	if err != nil {
		a.storeError(w, err)
		return
	}
	if err := writeJSON(w, http.StatusOK, newEventJSON(updated, userID)); err != nil {
		a.ErroMessage.Println(err)
	}
}

func (a *Application) DeleteEvent(w http.ResponseWriter, r *http.Request) {
	userID, _ := extractUserFromContext(r.Context())
	id, ok := a.pathID(w, r)
	if !ok {
		return
	}
	if err := a.Ticketing.Delete(r.Context(), id, userID); err != nil {
		a.storeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// MyEventsHandler lists the events the logged-in user organises.
func (a *Application) MyEventsHandler(w http.ResponseWriter, r *http.Request) {
	userID, _ := extractUserFromContext(r.Context())
	events, err := a.Ticketing.OrganizedBy(r.Context(), userID)
	if err != nil {
		a.serverError(w, err)
		return
	}
	if err := writeJSON(w, http.StatusOK, newEventsJSON(events, userID)); err != nil {
		a.ErroMessage.Println(err)
	}
}

// pathID reads the {id} path segment. Anything that isn't a UUID can't
// match a row, so it's a 404 rather than a database error.
func (a *Application) pathID(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.clientErrorJSON(w, http.StatusNotFound, "", "Not found.")
		return "", false
	}
	return id, true
}

// eventFilters reads the list filters and pagination from the query string.
func eventFilters(r *http.Request) (ticketing.Filter, *apiError) {
	q := r.URL.Query()
	f := ticketing.Filter{
		Name:     q.Get("eventName"),
		Location: q.Get("location"),
		Category: q.Get("category"),
		Upcoming: q.Get("upcoming") == "true",
		Limit:    ticketing.DefaultPageSize,
	}
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > ticketing.MaxPageSize {
			return f, fieldError("limit", "limit must be between 1 and 100.")
		}
		f.Limit = n
	}
	if v := q.Get("page"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			return f, fieldError("page", "page must be a positive integer.")
		}
		f.Offset = (n - 1) * f.Limit
	}
	return f, nil
}

package api

import (
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // so form timezones resolve even on hosts without zoneinfo

	accounts "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/accounts/domain"
	ticketing "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/ticketing/domain"
	"github.com/OlayiwolaSherrifSalawu/theTicketing.git/web"
	"github.com/google/uuid"
)

// Server-rendered pages for events and tickets. They call the
// same services as the JSON API, so both front doors enforce the same rules.

// flashMessages are the only messages ?msg= can show, so the query string
// can't be used to put arbitrary text on the page.
var flashMessages = map[string]string{
	"created":  "Your event is live.",
	"updated":  "Changes saved.",
	"deleted":  "Event deleted.",
	"invite":   "New invite link created. The old one no longer works.",
	"shared":   "Thanks! Your link is now on Near you.",
	"removed":  "Link removed.",
	"reported": "Thanks for the report. We'll look at it.",
	"kept":     "Link kept, and its reports cleared.",
	"blocked":  "Link removed. It can't be added again.",
	"booked":   "You're booked! Your tickets are below.",
}

// pageData is what every full page needs: the logged-in user (or nil),
// the active nav item, the footer year and an optional flash message.
func (a *Application) pageData(r *http.Request, active string) map[string]any {
	user := a.currentUser(r)
	return map[string]any{
		"User":   user,
		"Admin":  a.Accounts.IsModerator(user),
		"Active": active,
		"Year":   time.Now().Year(),
		"Flash":  flashMessages[r.URL.Query().Get("msg")],
	}
}

// currentUser returns the logged-in user, or nil for guests and for
// tokens whose user no longer exists.
func (a *Application) currentUser(r *http.Request) *accounts.User {
	id, ok := extractUserFromContext(r.Context())
	if !ok {
		if id, ok = a.authenticate(r); !ok {
			return nil
		}
	}
	user, err := a.Accounts.User(r.Context(), id)
	if err != nil {
		return nil
	}
	return user
}

func (a *Application) render(w http.ResponseWriter, status int, page string, data map[string]any) {
	if err := a.Templates.Render(w, status, page, data); err != nil {
		a.serverError(w, err)
	}
}

// notFound renders the 404 page for browsers and a JSON 404 for API clients.
func (a *Application) notFound(w http.ResponseWriter, r *http.Request) {
	if !wantsHTML(r) {
		a.clientErrorJSON(w, http.StatusNotFound, "", "Not found.")
		return
	}
	a.render(w, http.StatusNotFound, "not_found.tmpl", a.pageData(r, ""))
}

// NotFoundHandler catches every path no other route matches.
func (a *Application) NotFoundHandler(w http.ResponseWriter, r *http.Request) {
	a.notFound(w, r)
}

func wantsHTML(r *http.Request) bool {
	return r.Header.Get("HX-Request") != "" || strings.Contains(r.Header.Get("Accept"), "text/html")
}

// safeNext accepts only same-site paths for post-login redirects, so a
// crafted ?next= can't send someone to another site.
func safeNext(next string) string {
	if !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") || strings.HasPrefix(next, "/\\") {
		return ""
	}
	return next
}

// pageEvent loads the event named by the {id} path segment, rendering the
// 404 page itself when there's no such event or the visitor may not see it.
func (a *Application) pageEvent(w http.ResponseWriter, r *http.Request) (*ticketing.Event, bool) {
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.notFound(w, r)
		return nil, false
	}
	userID, _ := a.authenticate(r)
	event, err := a.Ticketing.Event(r.Context(), id, viewer(r, userID))
	if errors.Is(err, ticketing.ErrNotFound) {
		a.notFound(w, r)
		return nil, false
	}
	if err != nil {
		a.serverError(w, err)
		return nil, false
	}
	if event.IsPrivate() {
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("X-Robots-Tag", "noindex")
		w.Header().Set("Referrer-Policy", "same-origin")
	}
	return event, true
}

func isOwner(e *ticketing.Event, user *accounts.User) bool {
	return user != nil && e.OrganizedBy(user.ID)
}

// ---- Event page and booking ----

type bookingPanel struct {
	Event       *ticketing.Event
	StatusLabel string
	StatusClass string
	LoggedIn    bool
	IsOwner     bool
	Started     bool
	SoldOut     bool
	Sold        int
	MaxQty      int
	Quantity    int
	Total       string
	LoginURL    string
	Error       string
	Invite      string // "?invite=..." for visitors using an invite link
}

func newBookingPanel(e *ticketing.Event, user *accounts.User, qty int, errMsg, invite string) bookingPanel {
	card := buildEventCard(e)
	maxQty := min(ticketing.MaxPerBooking, e.AvailableTickets)
	qty = max(1, min(qty, maxQty))
	return bookingPanel{
		Event:       e,
		StatusLabel: card.StatusLabel,
		StatusClass: card.StatusClass,
		LoggedIn:    user != nil,
		IsOwner:     isOwner(e, user),
		Started:     e.Started(time.Now()),
		SoldOut:     e.SoldOut(),
		Sold:        e.Sold(),
		MaxQty:      maxQty,
		Quantity:    qty,
		Total:       web.Price(e.TotalCents(qty)),
		LoginURL:    "/login?next=" + url.QueryEscape("/event/"+e.Id+invite),
		Error:       errMsg,
		Invite:      invite,
	}
}

func (a *Application) EventPageHandler(w http.ResponseWriter, r *http.Request) {
	event, ok := a.pageEvent(w, r)
	if !ok {
		return
	}
	data := a.pageData(r, "")
	data["Event"] = event
	data["Card"] = buildEventCard(event)
	user := data["User"].(*accounts.User)
	data["Booking"] = newBookingPanel(event, user, 1, "", inviteQuery(r, event))
	if event.IsPrivate() && isOwner(event, user) {
		data["InviteURL"] = a.inviteURL(r, event)
	}
	a.render(w, http.StatusOK, "event.tmpl", data)
}

// BookingTotalHandler returns the formatted total for ?quantity=, for the
// quantity picker on the event page.
func (a *Application) BookingTotalHandler(w http.ResponseWriter, r *http.Request) {
	event, ok := a.pageEvent(w, r)
	if !ok {
		return
	}
	qty, _ := strconv.Atoi(r.URL.Query().Get("quantity"))
	qty = max(1, min(qty, ticketing.MaxPerBooking))
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprint(w, template.HTMLEscapeString(web.Price(event.TotalCents(qty))))
}

func (a *Application) BookPageHandler(w http.ResponseWriter, r *http.Request) {
	userID, _ := extractUserFromContext(r.Context())
	event, ok := a.pageEvent(w, r)
	if !ok {
		return
	}
	qty, _ := strconv.Atoi(r.PostFormValue("quantity")) // 0, which is refused, if it isn't a number
	who := viewer(r, userID)
	_, err := a.Ticketing.Book(r.Context(), event.Id, who, qty)
	switch {
	case err == nil:
		w.Header().Set("HX-Redirect", "/my/tickets?msg=booked")
		w.WriteHeader(http.StatusOK)
	case errors.Is(err, ticketing.ErrBadQuantity):
		a.renderBookingPanel(w, r, http.StatusUnprocessableEntity, event, 1,
			fmt.Sprintf("Choose between %d and %d tickets.", ticketing.MinPerBooking, ticketing.MaxPerBooking))
	case errors.Is(err, ticketing.ErrSoldOut), errors.Is(err, ticketing.ErrEventStarted):
		// Reload so the panel shows the seats that are actually left.
		if fresh, ferr := a.Ticketing.Event(r.Context(), event.Id, who); ferr == nil {
			event = fresh
		}
		msg := "This event has already started."
		status := http.StatusUnprocessableEntity
		if errors.Is(err, ticketing.ErrSoldOut) {
			status = http.StatusConflict
			msg = "Sorry, those tickets just sold out."
			if event.AvailableTickets > 0 {
				msg = fmt.Sprintf("Only %d left. Choose fewer tickets.", event.AvailableTickets)
			}
		}
		a.renderBookingPanel(w, r, status, event, qty, msg)
	case errors.Is(err, ticketing.ErrNotFound):
		a.notFound(w, r)
	default:
		a.serverError(w, err)
	}
}

func (a *Application) renderBookingPanel(w http.ResponseWriter, r *http.Request, status int, e *ticketing.Event, qty int, msg string) {
	panel := newBookingPanel(e, a.currentUser(r), qty, msg, inviteQuery(r, e))
	if err := a.Templates.RenderPartial(w, status, "event.tmpl", "booking_panel", panel); err != nil {
		a.serverError(w, err)
	}
}

// ---- Create and edit ----

// eventFormValues holds what the user typed, so a form with errors comes
// back exactly as they left it.
type eventFormValues struct {
	EventName, Location, Date, DateUTC, Description, Category, ImageURL string
	TotalCapacity, Price, TicketsTypes                                  string
	Visibility, StreamURL                                               string
}

type eventForm struct {
	Heading, Submit, Action, CancelURL string
	EventID                            string
	Sold                               int
	Values                             eventFormValues
	Errors                             map[string]string
	Categories                         []string
}

func newEventForm() eventForm {
	return eventForm{
		Heading:    "Create an event",
		Submit:     "Publish event",
		Action:     "/event/new",
		CancelURL:  "/my/events",
		Values:     eventFormValues{Category: ticketing.Categories[0], Visibility: ticketing.Public},
		Errors:     map[string]string{},
		Categories: ticketing.Categories,
	}
}

func editEventForm(e *ticketing.Event) eventForm {
	f := newEventForm()
	f.Heading, f.Submit = "Edit event", "Save changes"
	f.Action = "/event/" + e.Id + "/edit"
	f.CancelURL = "/event/" + e.Id
	f.EventID = e.Id
	f.Sold = e.Sold()
	f.Values = eventFormValues{
		EventName:     e.EventName,
		Location:      e.Location,
		Date:          e.StartTime.UTC().Format(dateTimeLocal),
		DateUTC:       e.StartTime.UTC().Format(time.RFC3339),
		Description:   e.Description,
		Category:      e.Category,
		ImageURL:      e.ImageURL,
		TotalCapacity: strconv.Itoa(e.TotalCapacity),
		Price:         priceInput(e.PriceCents),
		TicketsTypes:  e.TicketsTypes,
		Visibility:    e.Visibility,
		StreamURL:     e.StreamURL,
	}
	return f
}

const dateTimeLocal = "2006-01-02T15:04"

// parseEventForm reads the create/edit form. The date is interpreted in
// the browser's timezone (sent as tz), falling back to UTC.
func parseEventForm(w http.ResponseWriter, r *http.Request) (eventFormValues, eventInput, *apiError) {
	r.Body = http.MaxBytesReader(w, r.Body, eventBodyLimit)
	if err := r.ParseForm(); err != nil {
		return eventFormValues{}, eventInput{}, fieldError("", "The form couldn't be read. Please try again.")
	}
	v := eventFormValues{
		EventName:     r.PostFormValue("eventName"),
		Location:      r.PostFormValue("location"),
		Date:          r.PostFormValue("date"),
		Description:   r.PostFormValue("description"),
		Category:      r.PostFormValue("category"),
		ImageURL:      r.PostFormValue("imageUrl"),
		TotalCapacity: r.PostFormValue("totalCapacity"),
		Price:         r.PostFormValue("price"),
		TicketsTypes:  r.PostFormValue("ticketsTypes"),
		Visibility:    r.PostFormValue("visibility"),
		StreamURL:     r.PostFormValue("streamUrl"),
	}
	in := eventInput{
		EventName:    v.EventName,
		Location:     v.Location,
		Description:  v.Description,
		Category:     v.Category,
		ImageURL:     v.ImageURL,
		TicketsTypes: v.TicketsTypes,
		Visibility:   v.Visibility,
		StreamURL:    v.StreamURL,
	}

	loc, err := time.LoadLocation(r.PostFormValue("tz"))
	if err != nil || r.PostFormValue("tz") == "" {
		loc = time.UTC
	}
	if strings.TrimSpace(v.Date) != "" {
		in.StartTime, err = parseDateTimeLocal(strings.TrimSpace(v.Date), loc)
		if err != nil {
			return v, in, fieldError("date", "Choose a valid date and time.")
		}
	}
	if s := strings.TrimSpace(v.TotalCapacity); s != "" {
		if in.TotalCapacity, err = strconv.Atoi(s); err != nil {
			return v, in, fieldError("totalCapacity", "Enter a whole number of tickets.")
		}
	}
	if in.PriceCents, err = parsePriceCents(v.Price); err != nil {
		return v, in, fieldError("priceCents", "Enter a price like 25 or 25.50.")
	}
	return v, in, nil
}

func parseDateTimeLocal(s string, loc *time.Location) (time.Time, error) {
	t, err := time.ParseInLocation(dateTimeLocal, s, loc)
	if err != nil {
		t, err = time.ParseInLocation(dateTimeLocal+":05", s, loc)
	}
	return t, err
}

// parsePriceCents turns "25", "25.5", "$1,250.00" or "" (free) into cents
// without going through floating point.
func parsePriceCents(s string) (int, error) {
	s = strings.NewReplacer("$", "", ",", "", " ", "").Replace(s)
	if s == "" {
		return 0, nil
	}
	whole, frac, hasFrac := strings.Cut(s, ".")
	if whole == "" {
		whole = "0"
	}
	if hasFrac && (len(frac) == 0 || len(frac) > 2) {
		return 0, errors.New("bad cents")
	}
	for _, part := range []string{whole, frac} {
		for _, c := range part {
			if c < '0' || c > '9' {
				return 0, errors.New("not a number")
			}
		}
	}
	dollars, err := strconv.Atoi(whole)
	if err != nil || dollars > ticketing.MaxPriceCents/100 {
		return 0, errors.New("out of range")
	}
	cents := 0
	if frac != "" {
		frac += strings.Repeat("0", 2-len(frac))
		cents, _ = strconv.Atoi(frac)
	}
	return dollars*100 + cents, nil
}

// priceInput formats cents for the price field: "" for free, "25" or "25.50".
func priceInput(cents int) string {
	switch {
	case cents <= 0:
		return ""
	case cents%100 == 0:
		return strconv.Itoa(cents / 100)
	default:
		return fmt.Sprintf("%d.%02d", cents/100, cents%100)
	}
}

func (a *Application) NewEventPageHandler(w http.ResponseWriter, r *http.Request) {
	data := a.pageData(r, "events")
	data["Form"] = newEventForm()
	a.render(w, http.StatusOK, "manage_event.tmpl", data)
}

func (a *Application) CreateEventFormHandler(w http.ResponseWriter, r *http.Request) {
	userID, _ := extractUserFromContext(r.Context())
	form := newEventForm()
	values, in, verr := parseEventForm(w, r)
	form.Values = values
	if verr == nil {
		event, err := a.Ticketing.Publish(r.Context(), userID, ticketing.Details(in))
		var invalid *ticketing.InvalidError
		switch {
		case err == nil:
			w.Header().Set("HX-Redirect", "/event/"+event.Id+"?msg=created")
			w.WriteHeader(http.StatusOK)
			return
		case errors.As(err, &invalid):
			verr = fieldError(invalid.Field, invalid.Message)
		default:
			a.serverError(w, err)
			return
		}
	}
	form.Errors[verr.Field] = verr.Message
	a.renderEventForm(w, form)
}

// ownedEvent loads the {id} event for its organizer. Anyone else gets the
// 404 page, so drafts of other people's edit URLs reveal nothing.
func (a *Application) ownedEvent(w http.ResponseWriter, r *http.Request) (*ticketing.Event, bool) {
	event, ok := a.pageEvent(w, r)
	if !ok {
		return nil, false
	}
	userID, _ := extractUserFromContext(r.Context())
	if !event.OrganizedBy(userID) {
		a.notFound(w, r)
		return nil, false
	}
	return event, true
}

func (a *Application) EditEventPageHandler(w http.ResponseWriter, r *http.Request) {
	event, ok := a.ownedEvent(w, r)
	if !ok {
		return
	}
	data := a.pageData(r, "events")
	data["Form"] = editEventForm(event)
	a.render(w, http.StatusOK, "manage_event.tmpl", data)
}

func (a *Application) UpdateEventFormHandler(w http.ResponseWriter, r *http.Request) {
	event, ok := a.ownedEvent(w, r)
	if !ok {
		return
	}
	form := editEventForm(event)
	values, in, verr := parseEventForm(w, r)
	form.Values = values
	if verr == nil {
		_, err := a.Ticketing.Update(r.Context(), event.Id, *event.OrganizerId, ticketing.Details(in))
		var invalid *ticketing.InvalidError
		switch {
		case err == nil:
			w.Header().Set("HX-Redirect", "/event/"+event.Id+"?msg=updated")
			w.WriteHeader(http.StatusOK)
			return
		case errors.As(err, &invalid):
			verr = fieldError(invalid.Field, invalid.Message)
		case errors.Is(err, ticketing.ErrCapacityTooLow):
			verr = fieldError("totalCapacity", fmt.Sprintf("%d tickets are already sold, so capacity can't be lower than that.", form.Sold))
		case errors.Is(err, ticketing.ErrNotFound), errors.Is(err, ticketing.ErrForbidden):
			a.notFound(w, r)
			return
		default:
			a.serverError(w, err)
			return
		}
	}
	form.Errors[verr.Field] = verr.Message
	a.renderEventForm(w, form)
}

func (a *Application) renderEventForm(w http.ResponseWriter, form eventForm) {
	if err := a.Templates.RenderPartial(w, http.StatusUnprocessableEntity, "manage_event.tmpl", "event_form", form); err != nil {
		a.serverError(w, err)
	}
}

func (a *Application) DeleteEventFormHandler(w http.ResponseWriter, r *http.Request) {
	event, ok := a.ownedEvent(w, r)
	if !ok {
		return
	}
	if err := a.Ticketing.Delete(r.Context(), event.Id, *event.OrganizerId); err != nil {
		a.storeError(w, err)
		return
	}
	w.Header().Set("HX-Redirect", "/my/events?msg=deleted")
	w.WriteHeader(http.StatusOK)
}

// ResetInviteHandler replaces a private event's invite link.
func (a *Application) ResetInviteHandler(w http.ResponseWriter, r *http.Request) {
	event, ok := a.ownedEvent(w, r)
	if !ok {
		return
	}
	if err := a.Ticketing.ResetInvite(r.Context(), event.Id, *event.OrganizerId); err != nil {
		a.storeError(w, err)
		return
	}
	w.Header().Set("HX-Redirect", "/event/"+event.Id+"?msg=invite")
	w.WriteHeader(http.StatusOK)
}

// ---- My Events and My Tickets ----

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
	for _, t := range tickets {
		rows = append(rows, newTicketRow(t, ""))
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

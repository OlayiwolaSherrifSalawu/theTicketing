package web

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // so form timezones resolve even on hosts without zoneinfo

	accounts "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/accounts/domain"
	discovery "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/discovery/domain"
	ticketing "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/ticketing/domain"
	"github.com/OlayiwolaSherrifSalawu/theTicketing.git/web"
)

// The event page, booking, and creating and editing events. They call the same
// services as the JSON API, so both front doors enforce the same rules.

func isOwner(e *ticketing.Event, user *accounts.User) bool {
	return user != nil && e.OrganizedBy(user.ID)
}

// ---- Event page and booking ----

type bookingPanel struct {
	Event    *ticketing.Event
	Status   string
	LoggedIn bool
	IsOwner  bool
	Started  bool
	SoldOut  bool
	Sold     int
	MaxQty   int
	Quantity int
	Total    string
	Totals   string // the total for 1, 2, 3... tickets, separated by "|"
	Next     string // "?next=..." to come back here after logging in
	Error    string
	Invite   string // "?invite=..." for visitors using an invite link
}

func newBookingPanel(e *ticketing.Event, user *accounts.User, qty int, errMsg, invite string) bookingPanel {
	maxQty := min(ticketing.MaxPerBooking, e.AvailableTickets)
	qty = max(1, min(qty, maxQty))
	totals := make([]string, 0, ticketing.MaxPerBooking)
	for n := 1; n <= maxQty; n++ {
		totals = append(totals, web.Price(e.TotalCents(n)))
	}
	status := fmt.Sprintf("%d left", e.AvailableTickets)
	if e.SoldOut() {
		status = "Sold out"
	}
	return bookingPanel{
		Event:    e,
		Status:   status,
		LoggedIn: user != nil,
		IsOwner:  isOwner(e, user),
		Started:  e.Started(time.Now()),
		SoldOut:  e.SoldOut(),
		Sold:     e.Sold(),
		MaxQty:   maxQty,
		Quantity: qty,
		Total:    web.Price(e.TotalCents(qty)),
		Totals:   strings.Join(totals, "|"),
		Next:     "?next=" + url.QueryEscape("/event/"+e.Id+invite),
		Error:    errMsg,
		Invite:   invite,
	}
}

func (a *Application) EventPageHandler(w http.ResponseWriter, r *http.Request) {
	event, ok := a.pageEvent(w, r)
	if !ok {
		return
	}
	data := a.pageData(r, "")
	data["Event"] = event
	data["Theme"] = event.Category
	card := buildEventCard(event)
	data["Card"] = card
	if !event.IsPrivate() {
		data["Summary"] = summary(event)
		data["Picture"] = card.ImageURL
	}
	user := data["User"].(*accounts.User)
	data["Booking"] = newBookingPanel(event, user, 1, "", inviteQuery(r, event))
	data["IsOwner"] = isOwner(event, user)
	circle, err := a.eventFriends(r, event, user)
	if err != nil {
		a.serverError(w, err)
		return
	}
	data["Friends"] = circle
	a.render(w, http.StatusOK, "event.tmpl", data)
}

// summary describes an event in previews of links to it.
func summary(e *ticketing.Event) string {
	s := e.StartTime.UTC().Format("Mon, Jan 2, 2006") + ", " + e.Location + "."
	if e.Sample {
		s = "A sample event on theTicketing. It isn't really happening."
	}
	return discovery.CleanText(s+" "+e.Description, 200)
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
	case errors.Is(err, ticketing.ErrSample):
		a.renderBookingPanel(w, r, http.StatusUnprocessableEntity, event, 1, "")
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
	data["Theme"] = event.Category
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

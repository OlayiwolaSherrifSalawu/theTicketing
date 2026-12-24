package api

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	accounts "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/accounts/domain"
	ticketing "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/ticketing/domain"
)

func TestParsePriceCents(t *testing.T) {
	good := map[string]int{"": 0, "0": 0, "25": 2500, "25.5": 2550, "25.50": 2550, "$1,250.00": 125000, ".99": 99, " 3 ": 300}
	for in, want := range good {
		if got, err := parsePriceCents(in); err != nil || got != want {
			t.Errorf("parsePriceCents(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, in := range []string{"abc", "1.234", "1.", "-5", "1e3", "200000"} {
		if got, err := parsePriceCents(in); err == nil {
			t.Errorf("parsePriceCents(%q) = %d; want error", in, got)
		}
	}
	for cents, want := range map[int]string{0: "", 2500: "25", 2550: "25.50", 99: "0.99"} {
		if got := priceInput(cents); got != want {
			t.Errorf("priceInput(%d) = %q, want %q", cents, got, want)
		}
	}
}

func TestSafeNext(t *testing.T) {
	for in, want := range map[string]string{
		"/event/abc":           "/event/abc",
		"/my/tickets?x=1":      "/my/tickets?x=1",
		"":                     "",
		"https://evil.example": "",
		"//evil.example":       "",
		"/\\evil.example":      "",
		"javascript:alert(1)":  "",
	} {
		if got := safeNext(in); got != want {
			t.Errorf("safeNext(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestParseEventFormUsesBrowserTimezone(t *testing.T) {
	body := "eventName=Gig&location=Lagos&date=2030-03-14T19:00&tz=Africa%2FLagos&totalCapacity=100&price=12.5&category=Tech"
	req := httptest.NewRequest(http.MethodPost, "/event/new", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	_, in, verr := parseEventForm(httptest.NewRecorder(), req)
	if verr != nil {
		t.Fatal(verr)
	}
	// 19:00 in Lagos (UTC+1) is 18:00 UTC.
	if want := time.Date(2030, 3, 14, 18, 0, 0, 0, time.UTC); !in.StartTime.Equal(want) {
		t.Errorf("start = %v, want %v", in.StartTime.UTC(), want)
	}
	if in.TotalCapacity != 100 || in.PriceCents != 1250 || in.Category != "Tech" {
		t.Errorf("parsed = %+v", in)
	}

	for field, bad := range map[string]string{
		"date":          "eventName=x&date=tomorrow",
		"totalCapacity": "eventName=x&totalCapacity=lots",
		"priceCents":    "eventName=x&price=1.234",
	} {
		req := httptest.NewRequest(http.MethodPost, "/event/new", strings.NewReader(bad))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if _, _, verr := parseEventForm(httptest.NewRecorder(), req); verr == nil || verr.Field != field {
			t.Errorf("%s: got %v", field, verr)
		}
	}
}

// TestTemplatesRender renders every page and fragment with realistic data,
// as guest and as logged-in user, so template mistakes fail here rather
// than in front of a visitor.
func TestTemplatesRender(t *testing.T) {
	app := newTestApp(t)
	user := &accounts.User{ID: "u1", UserName: "ada"}
	owner := "u1"
	future := time.Now().Add(48 * time.Hour)
	event := &ticketing.Event{Id: "e1", EventName: "Jazz <Night>", Location: "Lagos", StartTime: future,
		TotalCapacity: 50, AvailableTickets: 12, PriceCents: 2500, Category: "Music", TicketsTypes: "GA",
		Description: "Line one\nLine two", OrganizerId: &owner}
	past := *event
	past.StartTime = time.Now().Add(-time.Hour)
	ticket := &ticketing.Ticket{Id: "t1", EventId: "e1", Quantity: 2, TotalCents: 5000, Status: ticketing.Confirmed,
		EventName: "Jazz <Night>", StartTime: future, Location: "Lagos"}
	cancelled := *ticket
	cancelled.Status = ticketing.Cancelled

	base := func(u *accounts.User) map[string]any {
		return map[string]any{"User": u, "Active": "browse", "Year": 2030, "Flash": "Saved."}
	}
	with := func(m map[string]any, kv ...any) map[string]any {
		for i := 0; i < len(kv); i += 2 {
			m[kv[i].(string)] = kv[i+1]
		}
		return m
	}
	grid := func(m map[string]any) map[string]any {
		return with(m, "Events", buildEventCards([]*ticketing.Event{event}), "Page", 1, "NextURL", "/events-partial?page=2",
			"Filtered", false, "Query", "", "Location", "", "Category", "Music", "Categories", ticketing.Categories)
	}
	card := buildEventCard(event)
	form := newEventForm()
	form.Errors["date"] = "Start time must be in the future."

	pages := []struct {
		page string
		data map[string]any
		want []string
	}{
		{"landing.tmpl", with(base(nil), "Next", &card, "Events", buildEventCards([]*ticketing.Event{event}), "Categories", ticketing.Categories), []string{"Next up", `href="/event/e1"`, "Coming up", `href="/events?category=Music"`, `action="/events"`}},
		{"landing.tmpl", with(base(nil), "Next", (*EventCard)(nil), "Events", []EventCard{}, "Categories", ticketing.Categories), []string{"Hosting an event", `href="/event/new"`}},
		{"browse.tmpl", grid(base(nil)), []string{"Log In", "Load more events", `href="/event/e1"`, `value="Music" class="peer sr-only" checked`}},
		{"browse.tmpl", grid(base(user)), []string{"My Tickets", "Log out", "ada"}},
		{"event.tmpl", with(base(nil), "Event", event, "Card", buildEventCard(event), "Booking", newBookingPanel(event, nil, 1, "", "")), []string{"Log in to book", "/login?next=%2Fevent%2Fe1", "Jazz &lt;Night&gt;"}},
		{"event.tmpl", with(base(&accounts.User{ID: "u2"}), "Event", event, "Card", buildEventCard(event), "Booking", newBookingPanel(event, &accounts.User{ID: "u2"}, 3, "Only 2 left.", "")), []string{"Get Tickets", `<option value="3" selected>`, "$75.00", "Only 2 left.",
			// The picker must not inherit the form's outerHTML swap, or the
			// first change replaces #booking-total and later ones do nothing.
			`hx-target="#booking-total" hx-trigger="change" hx-swap="innerHTML"`}},
		{"event.tmpl", with(base(user), "Event", event, "Card", buildEventCard(event), "Booking", newBookingPanel(event, user, 1, "", "")), []string{"You're the organizer", "38 of 50 tickets sold", "/event/e1/edit"}},
		{"event.tmpl", with(base(nil), "Event", &past, "Card", buildEventCard(&past), "Booking", newBookingPanel(&past, &accounts.User{ID: "u2"}, 1, "", "")), []string{"already started"}},
		{"manage_event.tmpl", with(base(user), "Form", form), []string{"Create an event", "Start time must be in the future.", `aria-invalid="true"`}},
		{"manage_event.tmpl", with(base(user), "Form", editEventForm(event)), []string{"Save changes", "Delete event", "38 already sold", `data-utc=`}},
		{"my_events.tmpl", with(base(user), "Rows", []myEventRow{{Event: event, Card: buildEventCard(event), Sold: 38}}), []string{"38</span> of 50 sold"}},
		{"my_events.tmpl", with(base(user), "Rows", []myEventRow{}), []string{"haven't created any events"}},
		{"my_tickets.tmpl", with(base(user), "Tickets", []ticketRow{newTicketRow(ticket, ""), newTicketRow(&cancelled, "")}), []string{"Cancel booking", "Confirmed", "Cancelled", "2 tickets"}},
		{"my_tickets.tmpl", with(base(user), "Tickets", []ticketRow{}), []string{"haven't booked any tickets"}},
		{"not_found.tmpl", base(nil), []string{"couldn't find that page"}},
		{"login.tmpl", map[string]any{"Next": "/event/e1"}, []string{`name="next" value="/event/e1"`}},
		{"signup.tmpl", map[string]any{}, []string{"Create Account"}},
	}
	for _, p := range pages {
		rec := httptest.NewRecorder()
		if err := app.Templates.Render(rec, http.StatusOK, p.page, p.data); err != nil {
			t.Errorf("%s: %v", p.page, err)
			continue
		}
		body := rec.Body.String()
		for _, want := range p.want {
			if !strings.Contains(body, want) {
				t.Errorf("%s: missing %q", p.page, want)
			}
		}
	}

	fragments := []struct {
		page, block string
		data        any
	}{
		{"browse.tmpl", "event_grid", grid(map[string]any{})},
		{"browse.tmpl", "event_grid", map[string]any{"Events": nil, "Page": 1, "Filtered": true}},
		{"event.tmpl", "booking_panel", newBookingPanel(event, user, 1, "", "")},
		{"manage_event.tmpl", "event_form", form},
		{"my_tickets.tmpl", "ticket_row", newTicketRow(ticket, "This event has started.")},
	}
	for _, f := range fragments {
		rec := httptest.NewRecorder()
		if err := app.Templates.RenderPartial(rec, http.StatusOK, f.page, f.block, f.data); err != nil {
			t.Errorf("%s/%s: %v", f.page, f.block, err)
		}
	}
}

func TestUnauthorizedPageRequests(t *testing.T) {
	app := newTestApp(t)
	app.InfoLogger.SetOutput(io.Discard)
	router := app.routers()

	// htmx request: asked to navigate to login, back to the current page.
	req := httptest.NewRequest(http.MethodPost, "/event/11111111-1111-1111-1111-111111111111/book", nil)
	req.Header.Set("HX-Request", "true")
	req.Header.Set("HX-Current-URL", "http://localhost/event/11111111-1111-1111-1111-111111111111")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if got := rec.Header().Get("HX-Redirect"); got != "/login?next=%2Fevent%2F11111111-1111-1111-1111-111111111111" {
		t.Errorf("HX-Redirect = %q", got)
	}

	// Unknown paths: HTML 404 for browsers, JSON for API clients.
	req = httptest.NewRequest(http.MethodGet, "/venues", nil)
	req.Header.Set("Accept", "text/html")
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "couldn't find that page") {
		t.Errorf("browser 404: %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/nope", nil))
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), `"error"`) {
		t.Errorf("API 404: %d %s", rec.Code, rec.Body.String())
	}
}

func TestSplitLanding(t *testing.T) {
	ev := func(name string, seats int) *ticketing.Event {
		return &ticketing.Event{Id: name, EventName: name, AvailableTickets: seats, TotalCapacity: 10}
	}
	next, rest := splitLanding([]*ticketing.Event{ev("soldout", 0), ev("a", 5), ev("b", 5), ev("c", 5), ev("d", 5)})
	if next == nil || next.Name != "a" {
		t.Fatalf("hero = %+v, want the first event with seats", next)
	}
	if len(rest) != landingCards || rest[0].Id != "soldout" || rest[1].Id != "b" {
		t.Errorf("rest = %v", rest)
	}
	if next, rest := splitLanding(nil); next != nil || len(rest) != 0 {
		t.Errorf("no events: %v, %v", next, rest)
	}
}

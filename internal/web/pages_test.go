package web

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	accounts "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/accounts/domain"
	discovery "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/discovery/domain"
	ticketing "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/ticketing/domain"
	"github.com/OlayiwolaSherrifSalawu/theTicketing.git/web"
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
	cards := buildEventCards([]*ticketing.Event{event})
	sample := *event
	sample.Sample = true
	samples := buildEventCards([]*ticketing.Event{&sample})
	now := time.Date(2027, 2, 1, 12, 0, 0, 0, time.UTC)
	wat := time.FixedZone("WAT", 3600)
	listed := listingCards([]discovery.Event{{URL: "https://tickets.example/1", Source: "Eventbrite", Title: "Tech Fest",
		StartsAt: time.Date(2027, 2, 22, 0, 0, 0, 0, wat)}}, wat, now)
	form := newEventForm()
	form.Errors["date"] = "Start time must be in the future."

	pages := []struct {
		page string
		data map[string]any
		want []string
	}{
		{"landing.tmpl", with(base(nil), "Theme", "Music", "Events", cards, "Days", calendar(cards, time.Now()), "Categories", ticketing.Categories), []string{`<html lang="en" data-theme="music">`, `href="#e-e1"`, `href="/event/e1"`, "Get tickets, $25.00", "12 left", `href="/discover?category=Music&amp;km=`, `action="/discover"`}},
		{"landing.tmpl", with(base(nil), "Events", []EventCard{}, "Days", calendar(nil, time.Now()), "Categories", ticketing.Categories), []string{"No events yet", "Hosting an event", `href="/event/new"`}},
		{"browse.tmpl", grid(base(nil)), []string{"Log in", "Load more events", `href="/event/e1"`, `value="Music" class="sr-only" checked`}},
		{"browse.tmpl", grid(base(user)), []string{"My tickets", "Log out", "ada"}},
		{"event.tmpl", with(base(nil), "Event", event, "Card", buildEventCard(event), "Booking", newBookingPanel(event, nil, 1, "", "")), []string{"You pay the organizer", "Log in to book", "/login?next=%2Fevent%2Fe1", "/signup?next=%2Fevent%2Fe1", "Jazz &lt;Night&gt;"}},
		{"event.tmpl", with(base(&accounts.User{ID: "u2"}), "Event", event, "Card", buildEventCard(event), "Booking", newBookingPanel(event, &accounts.User{ID: "u2"}, 3, "Only 2 left.", "")), []string{"Get tickets", `max="10" value="3"`, `data-totals="$25.00|$50.00|$75.00|`, `aria-live="polite">$75.00<`, "Only 2 left."}},
		{"event.tmpl", with(base(user), "Event", event, "Card", buildEventCard(event), "Booking", newBookingPanel(event, user, 1, "", "")), []string{"You're the organizer", "38 of 50 tickets sold", "/event/e1/edit"}},
		{"event.tmpl", with(base(nil), "Event", &past, "Card", buildEventCard(&past), "Booking", newBookingPanel(&past, &accounts.User{ID: "u2"}, 1, "", "")), []string{"already started"}},
		{"landing.tmpl", with(base(nil), "Place", "Lagos", "Events", listed, "Days", calendar(listed, now), "Picture", "https://site.example/p.png"), []string{"Coming up in Lagos", `href="https://tickets.example/1" target="_blank"`, `data-day="2027-02-22"`, "See it on Eventbrite", `property="og:image" content="https://site.example/p.png"`, `og:title" content="Pick a day`}},
		{"landing.tmpl", with(base(nil), "Samples", true, "Events", samples, "Days", calendar(samples, now)), []string{"None of them is really happening", "See the sample", "Sample event"}},
		{"event.tmpl", with(base(nil), "Event", &sample, "Card", samples[0], "Booking", newBookingPanel(&sample, &accounts.User{ID: "u2"}, 1, "", "")), []string{"please don't turn up", "it can't be booked"}},
		{"manage_event.tmpl", with(base(user), "Form", form), []string{"Create an event", "Start time must be in the future.", `aria-invalid="true"`}},
		{"manage_event.tmpl", with(base(user), "Form", editEventForm(event)), []string{"Save changes", "Delete event", "38 already sold", `data-utc=`}},
		{"my_events.tmpl", with(base(user), "Rows", []myEventRow{{Event: event, Card: buildEventCard(event), Sold: 38}}), []string{"38 of 50 sold"}},
		{"my_events.tmpl", with(base(user), "Rows", []myEventRow{}), []string{"haven't created any events"}},
		{"my_tickets.tmpl", with(base(user), "Tickets", []ticketRow{newTicketRow(ticket, ""), newTicketRow(&cancelled, "")}), []string{"Cancel booking", "Confirmed", "Cancelled", "2 tickets"}},
		{"my_tickets.tmpl", with(base(user), "Tickets", []ticketRow{}), []string{"haven't booked any tickets"}},
		{"not_found.tmpl", base(nil), []string{"couldn't find that page"}},
		{"login.tmpl", map[string]any{"Next": "/event/e1"}, []string{`name="next" value="/event/e1"`}},
		{"signup.tmpl", map[string]any{"Next": "/event/e1", "Soon": cards}, []string{"Create account", `name="confirmPassword"`, `data-show="password"`, `name="next" value="/event/e1"`, "Jazz &lt;Night&gt;"}},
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
	router := app.Routes()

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

func TestListingCards(t *testing.T) {
	wat := time.FixedZone("WAT", 3600)
	now := time.Date(2027, 1, 1, 23, 30, 0, 0, time.UTC) // already 2 January in Lagos
	day := func(d int) time.Time { return time.Date(2027, 1, d, 0, 0, 0, 0, wat) }
	cards := listingCards([]discovery.Event{
		{URL: "1", Title: "Yesterday", StartsAt: day(1)},
		{URL: "2", Title: "Today", StartsAt: day(2)},
		{URL: "3", Title: "Just started", StartsAt: now.Add(-time.Minute), HasTime: true},
		{URL: "4", Title: "Fair", StartsAt: day(5), Venue: "Hall"},
		{URL: "5", Title: "FAIR", StartsAt: day(5)},
		{URL: "6", Title: "From a member", StartsAt: day(6), Shared: true},
	}, wat, now)
	if len(cards) != 2 || cards[0].Name != "Today" || cards[1].Name != "Fair" {
		t.Fatalf("cards = %+v", cards)
	}
	if cards[0].Day() != "2027-01-02" || cards[0].PriceLabel != "See price" || cards[0].Location != "Lagos" || cards[1].Location != "Hall" {
		t.Errorf("first = %+v", cards[0])
	}
	// Midnight in Lagos is the day before in UTC; the strip keeps the real day.
	if days := calendar(cards, now); days[1].Event == nil || days[1].Event.Name != "Today" || days[4].Event == nil {
		t.Errorf("days = %+v", days[:5])
	}
}

func TestCalendar(t *testing.T) {
	now := time.Date(2026, 12, 26, 15, 0, 0, 0, time.UTC)
	at := func(name string, start time.Time) EventCard { return EventCard{ID: name, StartTime: start} }
	days := calendar([]EventCard{
		at("tonight", now.Add(time.Hour)),
		at("new year", time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)),
		at("later that day", time.Date(2027, 1, 1, 23, 59, 0, 0, time.UTC)),
		at("too far", now.AddDate(0, 3, 0)),
	}, now)
	if len(days) != stripDays || days[0].Event == nil || days[0].Event.ID != "tonight" || days[0].Mark != "Dec" || days[1].Mark != "S" {
		t.Errorf("first days = %+v", days[:2])
	}
	if d := days[6]; d.Mark != "Jan" || d.Event == nil || d.Event.ID != "new year" || d.More != 1 {
		t.Errorf("1 January = %+v", d)
	}
	if days[1].Event != nil || days[stripDays-1].Event != nil {
		t.Error("a day without events has one")
	}

	// With more events than the page lists, the strip stops where the list does.
	full := make([]EventCard, agendaEvents)
	for i := range full {
		full[i] = at("e", now.AddDate(0, 0, i/10))
	}
	if days := calendar(full, now); len(days) != 4 {
		t.Errorf("full list: %d days, want 4", len(days))
	}
}

// Every category has colours, and every photo a page can ask for exists.
func TestCategoryLooks(t *testing.T) {
	css, err := os.ReadFile("../../web/static/input.css")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range ticketing.Categories {
		if !strings.Contains(string(css), `[data-theme="`+strings.ToLower(c)+`"]`) {
			t.Errorf("%s has no colours in input.css", c)
		}
		for i := range 20 {
			if photo := web.Photo(c, fmt.Sprint(i)); photo == "" {
				t.Errorf("%s has no photo", c)
			} else if _, err := os.Stat("../../web" + photo); err != nil {
				t.Error(err)
			}
		}
	}
	if web.Photo("Other", "1") != "" {
		t.Error("an unknown category has a photo")
	}
}

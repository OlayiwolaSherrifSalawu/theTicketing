package web

import (
	"net/http"
	"net/url"
	"strconv"
	"time"

	ticketing "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/ticketing/domain"
)

const (
	stripDays    = 35 // how many days the home page's calendar covers
	agendaEvents = 40 // how many events it lists under it
)

// calendarDay is one day in the home page's calendar strip. Event is the
// first one that day, if any, and More is how many others there are.
type calendarDay struct {
	Date  time.Time
	Mark  string // the month on the first day shown and on the 1st, else the weekday
	Event *EventCard
	More  int
}

// HomePageHandler renders the landing page: a calendar strip of the coming
// weeks, and the events on it in date order.
func (a *Application) HomePageHandler(w http.ResponseWriter, r *http.Request) {
	cards, err := a.upcoming(r, agendaEvents)
	if err != nil {
		a.serverError(w, err)
		return
	}
	data := a.pageData(r, "")
	data["Events"] = cards
	data["Days"] = calendar(cards, time.Now())
	data["Categories"] = ticketing.Categories
	data["Place"] = defaultPlace
	data["Radius"] = homeRadius
	if len(cards) > 0 {
		data["Theme"] = cards[0].Category
		data["Samples"] = cards[0].Sample
	}
	a.render(w, http.StatusOK, "landing.tmpl", data)
}

// calendar lays out the days from now on. Days are in UTC; the page's script
// moves them to the visitor's timezone. When there are more events than the
// page lists, it stops at the last one listed, so that no day looks empty
// when it isn't.
func calendar(cards []EventCard, now time.Time) []calendarDay {
	first := now.UTC().Truncate(24 * time.Hour)
	n := stripDays
	if len(cards) == agendaEvents {
		n = min(n, dayIndex(first, cards[len(cards)-1].date())+1)
	}
	days := make([]calendarDay, n)
	for i := range days {
		d := first.AddDate(0, 0, i)
		days[i] = calendarDay{Date: d, Mark: d.Format("Mon")[:1]}
		if i == 0 || d.Day() == 1 {
			days[i].Mark = d.Format("Jan")
		}
	}
	for i := range cards {
		at := dayIndex(first, cards[i].date())
		if at < 0 || at >= n {
			continue
		}
		if days[at].Event == nil {
			days[at].Event = &cards[i]
		} else {
			days[at].More++
		}
	}
	return days
}

// date is the day the strip puts the event on, as midnight UTC.
func (c EventCard) date() time.Time {
	if c.Day() == "" {
		return c.StartTime.UTC().Truncate(24 * time.Hour)
	}
	y, m, d := c.Poster.At.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func dayIndex(first, t time.Time) int {
	return int(t.UTC().Truncate(24*time.Hour).Sub(first) / (24 * time.Hour))
}

// EventsHandler serves /events: the browse page for browsers, and the JSON
// listing for API clients.
func (a *Application) EventsHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Add("Vary", "Accept, HX-Request")
	if wantsHTML(r) {
		a.BrowsePageHandler(w, r)
		return
	}
	a.GetEvent(w, r)
}

// BrowsePageHandler renders the full browse-events page. It also serves
// /dashboard, where login lands.
func (a *Application) BrowsePageHandler(w http.ResponseWriter, r *http.Request) {
	data, err := a.browseData(r)
	if err != nil {
		a.serverError(w, err)
		return
	}
	for k, v := range a.pageData(r, "browse") {
		data[k] = v
	}
	data["Query"] = r.URL.Query().Get("eventName")
	data["Location"] = r.URL.Query().Get("location")
	data["Category"] = data["Filter"].(ticketing.Filter).Category
	data["Theme"] = data["Category"]
	data["Categories"] = ticketing.Categories
	a.render(w, http.StatusOK, "browse.tmpl", data)
}

// EventsPartialHandler is the htmx target for the search form and the
// "Load more" button: same query and view model, grid fragment only.
func (a *Application) EventsPartialHandler(w http.ResponseWriter, r *http.Request) {
	data, err := a.browseData(r)
	if err != nil {
		a.serverError(w, err)
		return
	}
	if err := a.Templates.RenderPartial(w, http.StatusOK, "browse.tmpl", "event_grid", data); err != nil {
		a.serverError(w, err)
	}
}

// browseData runs the browse query for the request's filters and builds
// what event_grid needs, including the URL of the next page if there
// may be one. Only upcoming events are listed.
func (a *Application) browseData(r *http.Request) (map[string]any, error) {
	filter, verr := eventFilters(r)
	if verr != nil {
		filter = ticketing.Filter{Name: filter.Name, Location: filter.Location, Category: filter.Category, Limit: ticketing.DefaultPageSize}
	}
	filter.Upcoming = true
	events, err := a.Ticketing.List(r.Context(), filter)
	if err != nil {
		return nil, err
	}

	page := filter.Offset/filter.Limit + 1
	nextURL := ""
	if len(events) == filter.Limit {
		q := url.Values{}
		for _, key := range []string{"eventName", "location", "category"} {
			if v := r.URL.Query().Get(key); v != "" {
				q.Set(key, v)
			}
		}
		q.Set("page", strconv.Itoa(page+1))
		nextURL = "/events-partial?" + q.Encode()
	}
	cards := buildEventCards(events)
	a.addFriends(r, cards)
	return map[string]any{
		"Events":   cards,
		"Page":     page,
		"NextURL":  nextURL,
		"Filtered": filter.Name != "" || filter.Location != "" || filter.Category != "",
		"Filter":   filter,
	}, nil
}

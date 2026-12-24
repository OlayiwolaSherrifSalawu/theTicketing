package web

import (
	"net/http"
	"net/url"
	"strconv"

	ticketing "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/ticketing/domain"
)

// landingCards is how many events the landing page lists under the hero.
const landingCards = 3

// HomePageHandler renders the landing page: the soonest event still on
// sale as the hero ticket, and the few after it.
func (a *Application) HomePageHandler(w http.ResponseWriter, r *http.Request) {
	events, err := a.Ticketing.List(r.Context(), ticketing.Filter{Upcoming: true})
	if err != nil {
		a.serverError(w, err)
		return
	}
	next, rest := splitLanding(events)
	data := a.pageData(r, "")
	data["Next"] = next
	data["Events"] = buildEventCards(rest)
	data["Categories"] = ticketing.Categories
	a.render(w, http.StatusOK, "landing.tmpl", data)
}

// splitLanding picks the first event with seats left for the hero and up
// to landingCards of the others. The hero is nil when none has seats.
func splitLanding(events []*ticketing.Event) (*EventCard, []*ticketing.Event) {
	var next *EventCard
	rest := []*ticketing.Event{}
	for _, e := range events {
		if next == nil && !e.SoldOut() {
			card := buildEventCard(e)
			next = &card
		} else if len(rest) < landingCards {
			rest = append(rest, e)
		}
	}
	return next, rest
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
	return map[string]any{
		"Events":   buildEventCards(events),
		"Page":     page,
		"NextURL":  nextURL,
		"Filtered": filter.Name != "" || filter.Location != "" || filter.Category != "",
		"Filter":   filter,
	}, nil
}

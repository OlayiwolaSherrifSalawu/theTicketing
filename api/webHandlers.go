package api

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strconv"

	"github.com/OlayiwolaSherrifSalawu/theTicketing.git/pkg/model"
	"github.com/OlayiwolaSherrifSalawu/theTicketing.git/pkg/model/theticket"
)

// landingCards is how many events the landing page lists under the hero.
const landingCards = 3

// HomePageHandler renders the landing page: the soonest event still on
// sale as the hero ticket, and the few after it.
func (a *Application) HomePageHandler(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	events, err := a.TheTicket.GetAllEvents(ctx, theticket.EventFilter{Upcoming: true})
	if err != nil {
		a.serverError(w, err)
		return
	}
	next, rest := splitLanding(events)
	data := a.pageData(r, "")
	data["Next"] = next
	data["Events"] = buildEventCards(rest)
	data["Categories"] = EventCategories
	a.render(w, http.StatusOK, "landing.tmpl", data)
}

// splitLanding picks the first event with seats left for the hero and up
// to landingCards of the others. The hero is nil when none has seats.
func splitLanding(events []*model.Event) (*EventCard, []*model.Event) {
	var next *EventCard
	rest := []*model.Event{}
	for _, e := range events {
		if next == nil && e.AvailableTickets > 0 {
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
	data["Category"] = data["Filter"].(theticket.EventFilter).Category
	data["Categories"] = EventCategories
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
		filter = theticket.EventFilter{Name: filter.Name, Location: filter.Location, Category: filter.Category, Limit: theticket.DefaultPageSize}
	}
	filter.Upcoming = true
	events, err := a.TheTicket.GetAllEvents(r.Context(), filter)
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

// responseRecorder is a minimal http.ResponseWriter that buffers what's
// written to it instead of sending it over the wire. It's deliberately not
// httptest.ResponseRecorder: that type lives in a *_test-oriented package
// and pulling it into a production request path is a smell worth avoiding —
// this ~10-line version does exactly what we need with no test-only baggage.
type responseRecorder struct {
	status int
	body   bytes.Buffer
	header http.Header
}

func newResponseRecorder() *responseRecorder {
	return &responseRecorder{status: http.StatusOK, header: make(http.Header)}
}

func (r *responseRecorder) Header() http.Header         { return r.header }
func (r *responseRecorder) Write(b []byte) (int, error) { return r.body.Write(b) }
func (r *responseRecorder) WriteHeader(status int)      { r.status = status }

// LoginPageHandler renders the login page on a normal GET.
func (a *Application) LoginPageHandler(w http.ResponseWriter, r *http.Request) {
	next := safeNext(r.URL.Query().Get("next"))
	if _, ok := a.authenticate(r); ok {
		http.Redirect(w, r, cmp.Or(next, "/events"), http.StatusSeeOther)
		return
	}
	a.render(w, http.StatusOK, "login.tmpl", map[string]any{"Next": next})
}

// LoginFormHandler wraps LoginUser the same way SignupFormHandler wraps
// CreateUserHandler. One difference from signup: LoginUser only ever
// returns a bare 401 on bad credentials — deliberately not distinguishing
// "no such email" from "wrong password" (that distinction is exactly what
// you don't want to leak to an attacker doing account enumeration). So
// unlike signup, we don't try to unpack a structured field error here —
// any 4xx/5xx just becomes one generic message.
func (a *Application) LoginFormHandler(w http.ResponseWriter, r *http.Request) {
	bodyBytes, err := io.ReadAll(r.Body)
	if err != nil {
		a.serverError(w, err)
		return
	}

	var submitted struct {
		dto
		Next string `json:"next"`
	}
	_ = json.Unmarshal(bodyBytes, &submitted)
	next := safeNext(submitted.Next)

	r.Body = io.NopCloser(bytes.NewReader(bodyBytes))
	rec := newResponseRecorder()
	a.LoginUser(rec, r)

	if rec.status >= http.StatusBadRequest {
		data := map[string]any{
			"Email": submitted.EmailAddress,
			"Error": "Incorrect email or password.",
			"Next":  next,
		}
		if err := a.Templates.RenderPartial(w, rec.status, "login.tmpl", "login_form", data); err != nil {
			a.serverError(w, err)
		}
		return
	}

	// LoginUser sets the "access" cookie via http.SetCookie on the
	// recorder's header — that only exists in our buffer right now, so we
	// have to copy it onto the real ResponseWriter before it does anything
	// useful for the browser.
	for _, cookie := range rec.header.Values("Set-Cookie") {
		w.Header().Add("Set-Cookie", cookie)
	}

	w.Header().Set("HX-Redirect", cmp.Or(next, "/dashboard"))
	w.WriteHeader(http.StatusOK)
}

func (a *Application) SignupPageHandler(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.authenticate(r); ok {
		http.Redirect(w, r, "/events", http.StatusSeeOther)
		return
	}
	a.render(w, http.StatusOK, "signup.tmpl", map[string]any{})
}

// SignupFormHandler is the htmx target for the signup form. It doesn't
// duplicate CreateUserHandler's decode/validate/insert logic — it captures
// whatever CreateUserHandler would have written to a real client, and
// decodes that back into a struct to decide what HTML to render. This
// keeps CreateUserHandler as the single source of truth for "what counts
// as a valid signup," for both the JSON API and this HTML form.
func (a *Application) SignupFormHandler(w http.ResponseWriter, r *http.Request) {
	bodyBytes, err := io.ReadAll(r.Body)
	if err != nil {
		a.serverError(w, err)
		return
	}

	// Best-effort decode, only used to repopulate the form on error —
	// CreateUserHandler does its own (authoritative) decode below.
	var submitted dto
	_ = json.Unmarshal(bodyBytes, &submitted)

	r.Body = io.NopCloser(bytes.NewReader(bodyBytes))
	rec := newResponseRecorder()
	a.CreateUserHandler(rec, r)

	if rec.status >= http.StatusBadRequest {
		data := map[string]any{
			"Username": submitted.UserName,
			"Email":    submitted.EmailAddress,
		}

		var apiErr apiError
		if err := json.Unmarshal(rec.body.Bytes(), &apiErr); err == nil && apiErr.Message != "" {
			if apiErr.Field == "password" {
				data["PasswordError"] = apiErr.Message
			} else {
				data["Error"] = apiErr.Message
			}
		} else {
			// CreateUserHandler fell back to a's plain-text clientError/
			// serverError helpers (not our JSON one) — e.g. a malformed
			// body or a DB failure. Don't leak that raw text into the UI;
			// show a safe generic message instead.
			data["Error"] = "Something went wrong creating your account. Please try again."
		}

		if err := a.Templates.RenderPartial(w, rec.status, "signup.tmpl", "signup_form", data); err != nil {
			a.serverError(w, err)
		}
		return
	}

	// Success: send the browser to the login page. HX-Redirect tells htmx
	// to do a full navigation rather than swap this response's body in.
	w.Header().Set("HX-Redirect", "/login")
	w.WriteHeader(http.StatusOK)
}

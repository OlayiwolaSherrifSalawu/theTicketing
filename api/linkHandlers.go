package api

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	ticketing "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/ticketing/domain"
	"github.com/OlayiwolaSherrifSalawu/theTicketing.git/pkg/discover"
)

// Members can add events we didn't find by pasting a link. It takes two
// steps: we read what the page says, then they check it and publish.

const (
	linkBodyLimit = 32 << 10
	maxLinkAhead  = 2 // years
)

type linkFormValues struct {
	URL, Title, Place, Venue, Date, Time, EndDate string
	Category, Price, ImageURL                     string
}

type linkForm struct {
	Details    bool // the second step
	Note       string
	Values     linkFormValues
	Errors     map[string]string
	Places     []discover.Place
	Categories []string
}

type sharedRow struct {
	discover.SharedLink
	Day string
}

func newLinkForm(v linkFormValues, details bool) linkForm {
	return linkForm{Details: details, Values: v, Errors: map[string]string{}, Places: discover.Places, Categories: ticketing.Categories}
}

func (a *Application) AddLinkPageHandler(w http.ResponseWriter, r *http.Request) {
	userID, _ := extractUserFromContext(r.Context())
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	links, err := a.Discover.Store.SharedBy(ctx, userID)
	if err != nil {
		a.serverError(w, err)
		return
	}
	rows := make([]sharedRow, 0, len(links))
	for _, l := range links {
		rows = append(rows, newSharedRow(l))
	}
	data := a.pageData(r, "discover")
	data["Form"] = newLinkForm(linkFormValues{}, false)
	data["Links"] = rows
	a.render(w, http.StatusOK, "add_link.tmpl", data)
}

// LinkDetailsHandler answers the first step with the details form, filled
// in from the page when it can be read.
func (a *Application) LinkDetailsHandler(w http.ResponseWriter, r *http.Request) {
	userID, _ := extractUserFromContext(r.Context())
	r.Body = http.MaxBytesReader(w, r.Body, linkBodyLimit)
	raw := strings.TrimSpace(r.PostFormValue("url"))
	link, err := discover.CleanLink(raw)
	if err != nil {
		form := newLinkForm(linkFormValues{URL: raw}, false)
		form.Errors["url"] = "Paste the full link to the event, like https://example.com/event."
		a.renderLinkForm(w, http.StatusUnprocessableEntity, form)
		return
	}

	d, err := a.Links.Read(r.Context(), userID, link)
	form := newLinkForm(linkFormValues{
		URL: link, Title: d.Title, Place: d.Place, Venue: d.Venue, Date: d.Date, Time: d.Time, EndDate: d.EndDate,
		Category: d.Category, ImageURL: d.ImageURL,
	}, true)
	if d.IsFree != nil {
		form.Values.Price = "paid"
		if *d.IsFree {
			form.Values.Price = "free"
		}
	}
	switch {
	case errors.Is(err, discover.ErrTooManyLookups):
		form.Note = "You've looked up a lot of links this hour, so please fill this one in yourself."
	case err != nil || d.Title == "":
		form.Note = "We couldn't read the details from that page, so please fill them in."
	default:
		form.Note = "We filled in what the page says. Check it before you add it."
	}
	a.renderLinkForm(w, http.StatusOK, form)
}

func (a *Application) AddLinkHandler(w http.ResponseWriter, r *http.Request) {
	userID, _ := extractUserFromContext(r.Context())
	r.Body = http.MaxBytesReader(w, r.Body, linkBodyLimit)
	field := func(name string) string {
		// Postgres rejects NUL bytes and broken UTF-8.
		s := strings.ReplaceAll(strings.ToValidUTF8(r.PostFormValue(name), ""), "\x00", "")
		return strings.TrimSpace(s)
	}
	form := newLinkForm(linkFormValues{
		URL: field("url"), Title: field("title"), Place: field("place"), Venue: field("venue"),
		Date: field("date"), Time: field("time"), EndDate: field("endDate"),
		Category: field("category"), Price: field("price"), ImageURL: field("imageUrl"),
	}, true)

	event, verr := form.Values.toEvent(time.Now())
	if verr == nil {
		ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
		defer cancel()
		err := a.Discover.Store.Share(ctx, userID, event)
		switch {
		case err == nil:
			w.Header().Set("HX-Redirect", "/discover/add?msg=shared")
			w.WriteHeader(http.StatusOK)
			return
		case errors.Is(err, discover.ErrAlreadyListed):
			verr = fieldError("url", "That event is already on Near you.")
		case errors.Is(err, discover.ErrBlocked):
			verr = fieldError("url", "That link was removed from Near you and can't be added again.")
		case errors.Is(err, discover.ErrTooManyShared):
			verr = fieldError("url", "You've added a lot of links today. Try again tomorrow.")
		default:
			a.serverError(w, err)
			return
		}
	}
	form.Errors[verr.Field] = verr.Message
	a.renderLinkForm(w, http.StatusUnprocessableEntity, form)
}

func (a *Application) RemoveLinkHandler(w http.ResponseWriter, r *http.Request) {
	userID, _ := extractUserFromContext(r.Context())
	r.Body = http.MaxBytesReader(w, r.Body, linkBodyLimit)
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	removed, err := a.Discover.Store.Unshare(ctx, userID, r.PostFormValue("url"))
	if err != nil {
		a.serverError(w, err)
		return
	}
	if !removed {
		a.notFound(w, r)
		return
	}
	w.Header().Set("HX-Redirect", "/discover/add?msg=removed")
	w.WriteHeader(http.StatusOK)
}

func (a *Application) renderLinkForm(w http.ResponseWriter, status int, form linkForm) {
	if err := a.Templates.RenderPartial(w, status, "add_link.tmpl", "link_form", form); err != nil {
		a.serverError(w, err)
	}
}

// toEvent validates the details. Dates are read as local to the place, so
// it doesn't matter where the person adding the link is.
func (v linkFormValues) toEvent(now time.Time) (discover.Event, *apiError) {
	var e discover.Event
	link, err := discover.CleanLink(v.URL)
	if err != nil {
		return e, fieldError("url", "That link doesn't work here. Use a different one.")
	}
	if v.Title == "" || utf8.RuneCountInString(v.Title) > 255 {
		return e, fieldError("title", "Event name is required (max 255 characters).")
	}
	place, ok := discover.FindPlace(v.Place)
	if !ok {
		return e, fieldError("place", "Choose the place nearest the event.")
	}
	zone := place.City.Zone
	day, err := time.ParseInLocation(time.DateOnly, v.Date, zone)
	if err != nil {
		return e, fieldError("date", "Choose the date it starts.")
	}
	start := day
	if v.Time != "" {
		t, err := time.Parse("15:04", v.Time)
		if err != nil {
			return e, fieldError("time", "Enter a time like 19:00.")
		}
		start = time.Date(day.Year(), day.Month(), day.Day(), t.Hour(), t.Minute(), 0, 0, zone)
	}
	end := day.AddDate(0, 0, 1)
	if v.Time != "" {
		end = start.Add(3 * time.Hour)
	}
	if v.EndDate != "" {
		last, err := time.ParseInLocation(time.DateOnly, v.EndDate, zone)
		if err != nil || last.Before(day) {
			return e, fieldError("endDate", "The last day can't be before the first.")
		}
		if last.After(day) {
			end = last.AddDate(0, 0, 1)
		}
	}
	switch {
	case !end.After(now):
		return e, fieldError("date", "That date has passed.")
	case end.After(now.AddDate(maxLinkAhead, 0, 0)):
		return e, fieldError("date", "Events can be at most two years ahead.")
	}
	if !slices.Contains(ticketing.Categories, v.Category) {
		return e, fieldError("category", "Choose a category.")
	}
	var free *bool
	if v.Price == "free" || v.Price == "paid" {
		isFree := v.Price == "free"
		free = &isFree
	}
	image := v.ImageURL
	if len(image) > 2000 || !strings.HasPrefix(image, "https://") || !isWebURL(image) {
		image = ""
	}
	if utf8.RuneCountInString(v.Venue) > 255 {
		v.Venue = string([]rune(v.Venue)[:255])
	}
	address := place.Name
	if place.Name != place.City.Name {
		address += ", " + place.City.Name
	}
	return discover.Event{
		URL: link, Source: discover.SiteName(link), City: place.City.Key,
		Title: v.Title, Venue: v.Venue, Address: address, Lat: place.Lat, Lng: place.Lng,
		StartsAt: start, EndsAt: end, HasTime: v.Time != "", ImageURL: image, Category: v.Category, IsFree: free,
	}, nil
}

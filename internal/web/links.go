package web

import (
	"errors"
	"net/http"
	"strings"

	discovery "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/discovery/domain"
)

// Members can add events we didn't find by pasting a link. It takes two
// steps: we read what the page says, then they check it and publish.

const linkBodyLimit = 32 << 10

type linkForm struct {
	Details    bool // the second step
	Note       string
	Values     discovery.Submission
	Errors     map[string]string
	Places     []discovery.Place
	Categories []string
}

type sharedRow struct {
	discovery.SharedLink
	Day string
}

func newLinkForm(v discovery.Submission, details bool) linkForm {
	return linkForm{Details: details, Values: v, Errors: map[string]string{}, Places: discovery.Places, Categories: discovery.Categories}
}

func (a *Application) AddLinkPageHandler(w http.ResponseWriter, r *http.Request) {
	userID, _ := extractUserFromContext(r.Context())
	links, err := a.Discovery.SharedBy(r.Context(), userID)
	if err != nil {
		a.serverError(w, err)
		return
	}
	rows := make([]sharedRow, 0, len(links))
	for _, l := range links {
		rows = append(rows, newSharedRow(l))
	}
	data := a.pageData(r, "discover")
	data["Form"] = newLinkForm(discovery.Submission{}, false)
	data["Links"] = rows
	a.render(w, http.StatusOK, "add_link.tmpl", data)
}

// LinkDetailsHandler answers the first step with the details form, filled
// in from the page when it can be read.
func (a *Application) LinkDetailsHandler(w http.ResponseWriter, r *http.Request) {
	userID, _ := extractUserFromContext(r.Context())
	r.Body = http.MaxBytesReader(w, r.Body, linkBodyLimit)
	raw := strings.TrimSpace(r.PostFormValue("url"))
	link, err := discovery.CleanLink(raw)
	if err != nil {
		form := newLinkForm(discovery.Submission{URL: raw}, false)
		form.Errors["url"] = "Paste the full link to the event, like https://example.com/event."
		a.renderLinkForm(w, http.StatusUnprocessableEntity, form)
		return
	}

	d, err := a.Discovery.LookUp(r.Context(), userID, link)
	form := newLinkForm(discovery.Submission{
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
	case errors.Is(err, discovery.ErrTooManyLookups):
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
	form := newLinkForm(discovery.Submission{
		URL: field("url"), Title: field("title"), Place: field("place"), Venue: field("venue"),
		Date: field("date"), Time: field("time"), EndDate: field("endDate"),
		Category: field("category"), Price: field("price"), ImageURL: field("imageUrl"),
	}, true)

	var invalid *discovery.InvalidError
	err := a.Discovery.Share(r.Context(), userID, form.Values)
	switch {
	case err == nil:
		w.Header().Set("HX-Redirect", "/discover/add?msg=shared")
		w.WriteHeader(http.StatusOK)
		return
	case errors.As(err, &invalid):
		form.Errors[invalid.Field] = invalid.Message
	case errors.Is(err, discovery.ErrAlreadyListed):
		form.Errors["url"] = "That event is already on Near you."
	case errors.Is(err, discovery.ErrBlocked):
		form.Errors["url"] = "That link was removed from Near you and can't be added again."
	case errors.Is(err, discovery.ErrTooManyShared):
		form.Errors["url"] = "You've added a lot of links today. Try again tomorrow."
	default:
		a.serverError(w, err)
		return
	}
	a.renderLinkForm(w, http.StatusUnprocessableEntity, form)
}

func (a *Application) RemoveLinkHandler(w http.ResponseWriter, r *http.Request) {
	userID, _ := extractUserFromContext(r.Context())
	r.Body = http.MaxBytesReader(w, r.Body, linkBodyLimit)
	a.finishLinkAction(w, r, a.Discovery.Unshare(r.Context(), userID, r.PostFormValue("url")), "/discover/add?msg=removed")
}

func (a *Application) renderLinkForm(w http.ResponseWriter, status int, form linkForm) {
	if err := a.Templates.RenderPartial(w, status, "add_link.tmpl", "link_form", form); err != nil {
		a.serverError(w, err)
	}
}

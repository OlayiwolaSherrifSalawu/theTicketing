package api

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/OlayiwolaSherrifSalawu/theTicketing.git/pkg/discover"
	"github.com/OlayiwolaSherrifSalawu/theTicketing.git/pkg/model"
)

// Members report bad shared links; the moderator keeps or removes them.

var reportReasons = []string{"Scam or misleading", "Spam, or not an event", "Wrong date, place or price", "Offensive"}

type reportForm struct {
	Link    sharedRow
	Reasons []string
	Error   string
}

type moderatedRow struct {
	discover.ModeratedLink
	Day string
}

// isAdmin reports whether a user moderates the site: the account whose
// email is in the AdminEmail setting. With no setting, nobody does.
func (a *Application) isAdmin(u *model.User) bool {
	return u != nil && a.AdminEmail != "" && u.EmailAddress == a.AdminEmail
}

func (a *Application) ReportPageHandler(w http.ResponseWriter, r *http.Request) {
	form, ok := a.reportForm(w, r, r.URL.Query().Get("url"))
	if !ok {
		return
	}
	data := a.pageData(r, "discover")
	data["Form"] = form
	a.render(w, http.StatusOK, "report_link.tmpl", data)
}

func (a *Application) ReportLinkHandler(w http.ResponseWriter, r *http.Request) {
	userID, _ := extractUserFromContext(r.Context())
	r.Body = http.MaxBytesReader(w, r.Body, linkBodyLimit)
	form, ok := a.reportForm(w, r, r.PostFormValue("url"))
	if !ok {
		return
	}
	reason := r.PostFormValue("reason")
	if !slices.Contains(reportReasons, reason) {
		form.Error = "Choose what's wrong with it."
		if err := a.Templates.RenderPartial(w, http.StatusUnprocessableEntity, "report_link.tmpl", "report_form", form); err != nil {
			a.serverError(w, err)
		}
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	a.finishLinkAction(w, r, a.Discover.Store.Report(ctx, userID, form.Link.URL, reason), "/discover?msg=reported")
}

// reportForm loads the link being reported, answering 404 itself when there
// is no such link.
func (a *Application) reportForm(w http.ResponseWriter, r *http.Request, url string) (reportForm, bool) {
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	link, err := a.Discover.Store.Shared(ctx, url)
	if errors.Is(err, discover.ErrNoLink) {
		a.notFound(w, r)
		return reportForm{}, false
	}
	if err != nil {
		a.serverError(w, err)
		return reportForm{}, false
	}
	return reportForm{Link: newSharedRow(link), Reasons: reportReasons}, true
}

// RequireAdmin hides moderation pages from everyone else.
func (a *Application) RequireAdmin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !a.isAdmin(a.currentUser(r)) {
			a.notFound(w, r)
			return
		}
		next(w, r)
	}
}

func (a *Application) ReviewLinksHandler(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	links, err := a.Discover.Store.ForReview(ctx)
	if err != nil {
		a.serverError(w, err)
		return
	}
	rows := make([]moderatedRow, 0, len(links))
	for _, l := range links {
		rows = append(rows, moderatedRow{l, linkDay(l.SharedLink)})
	}
	data := a.pageData(r, "review")
	data["Links"] = rows
	a.render(w, http.StatusOK, "review_links.tmpl", data)
}

func (a *Application) KeepLinkHandler(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, linkBodyLimit)
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	a.finishLinkAction(w, r, a.Discover.Store.Keep(ctx, r.PostFormValue("url")), "/admin/links?msg=kept")
}

func (a *Application) BlockLinkHandler(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, linkBodyLimit)
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	a.finishLinkAction(w, r, a.Discover.Store.Remove(ctx, r.PostFormValue("url")), "/admin/links?msg=blocked")
}

func (a *Application) finishLinkAction(w http.ResponseWriter, r *http.Request, err error, next string) {
	switch {
	case errors.Is(err, discover.ErrNoLink):
		a.notFound(w, r)
	case err != nil:
		a.serverError(w, err)
	default:
		w.Header().Set("HX-Redirect", next)
		w.WriteHeader(http.StatusOK)
	}
}

func newSharedRow(l discover.SharedLink) sharedRow { return sharedRow{l, linkDay(l)} }

// linkDay is the event's date where it takes place.
func linkDay(l discover.SharedLink) string {
	zone := time.UTC
	if p, ok := discover.FindPlace(l.Address); ok {
		zone = p.City.Zone
	}
	return l.StartsAt.In(zone).Format("Mon, 2 Jan 2006")
}

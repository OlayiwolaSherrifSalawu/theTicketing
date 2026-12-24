package web

import (
	"errors"
	"net/http"

	discovery "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/discovery/domain"
)

// Members report bad shared links; the moderator keeps or removes them.

type reportForm struct {
	Link    sharedRow
	Reasons []string
	Error   string
}

type moderatedRow struct {
	discovery.ModeratedLink
	Day string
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
	err := a.Discovery.Report(r.Context(), userID, form.Link.URL, r.PostFormValue("reason"))
	if errors.Is(err, discovery.ErrBadReason) {
		form.Error = "Choose what's wrong with it."
		if err := a.Templates.RenderPartial(w, http.StatusUnprocessableEntity, "report_link.tmpl", "report_form", form); err != nil {
			a.serverError(w, err)
		}
		return
	}
	a.finishLinkAction(w, r, err, "/discover?msg=reported")
}

// reportForm loads the link being reported, answering 404 itself when there
// is no such link.
func (a *Application) reportForm(w http.ResponseWriter, r *http.Request, url string) (reportForm, bool) {
	link, err := a.Discovery.SharedLink(r.Context(), url)
	if errors.Is(err, discovery.ErrNoLink) {
		a.notFound(w, r)
		return reportForm{}, false
	}
	if err != nil {
		a.serverError(w, err)
		return reportForm{}, false
	}
	return reportForm{Link: newSharedRow(link), Reasons: discovery.ReportReasons}, true
}

// RequireAdmin hides moderation pages from everyone else.
func (a *Application) RequireAdmin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !a.Accounts.IsModerator(a.currentUser(r)) {
			a.notFound(w, r)
			return
		}
		next(w, r)
	}
}

func (a *Application) ReviewLinksHandler(w http.ResponseWriter, r *http.Request) {
	links, err := a.Discovery.ForReview(r.Context())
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
	a.finishLinkAction(w, r, a.Discovery.Keep(r.Context(), r.PostFormValue("url")), "/admin/links?msg=kept")
}

func (a *Application) BlockLinkHandler(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, linkBodyLimit)
	a.finishLinkAction(w, r, a.Discovery.Block(r.Context(), r.PostFormValue("url")), "/admin/links?msg=blocked")
}

func (a *Application) finishLinkAction(w http.ResponseWriter, r *http.Request, err error, next string) {
	switch {
	case errors.Is(err, discovery.ErrNoLink):
		a.notFound(w, r)
	case err != nil:
		a.serverError(w, err)
	default:
		w.Header().Set("HX-Redirect", next)
		w.WriteHeader(http.StatusOK)
	}
}

func newSharedRow(l discovery.SharedLink) sharedRow { return sharedRow{l, linkDay(l)} }

// linkDay is the event's date where it takes place.
func linkDay(l discovery.SharedLink) string { return l.LocalStart().Format("Mon, 2 Jan 2006") }

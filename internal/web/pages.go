package web

import (
	"errors"
	"net/http"
	"strings"
	"time"

	accounts "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/accounts/domain"
	ticketing "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/ticketing/domain"
	"github.com/google/uuid"
)

// What every page shares: its data, rendering, and the 404 page.

// flashMessages are the only messages ?msg= can show, so the query string
// can't be used to put arbitrary text on the page.
var flashMessages = map[string]string{
	"welcome":          "Your account is ready, and you're logged in.",
	"created":          "Your event is live.",
	"updated":          "Changes saved.",
	"deleted":          "Event deleted.",
	"invite":           "New invite link created. The old one no longer works.",
	"shared":           "Thanks! Your link is now on Near you.",
	"removed":          "Link removed.",
	"reported":         "Thanks for the report. We'll look at it.",
	"kept":             "Link kept, and its reports cleared.",
	"blocked":          "Link removed. It can't be added again.",
	"account-deleted":  "Your account has been deleted.",
	"password-reset":   "Your password has been changed. Log in with the new one.",
	googleFailed:       "Google sign-in didn't finish. Please try again.",
	"google-connected": "Google is connected. You can log in with it from now on.",
	"booked":           "You're booked! Your tickets are below.",
}

// pageData is what every full page needs: the logged-in user (or nil),
// the active nav item, the footer year and an optional flash message.
func (a *Application) pageData(r *http.Request, active string) map[string]any {
	user := a.currentUser(r)
	waiting := 0
	if user != nil {
		var err error
		if waiting, err = a.Friends.Waiting(r.Context(), user.ID); err != nil {
			a.logError(err) // the page is still worth showing without the number
		}
	}
	return map[string]any{
		"User":    user,
		"Waiting": waiting, // friend requests and invitations to answer
		"Admin":   a.Accounts.IsModerator(user),
		"Active":  active,
		"Year":    time.Now().Year(),
		"Flash":   flashMessages[r.URL.Query().Get("msg")],
	}
}

// currentUser returns the logged-in user, or nil for guests.
func (a *Application) currentUser(r *http.Request) *accounts.User {
	if user, ok := r.Context().Value(userKey{}).(*accounts.User); ok {
		return user
	}
	user, err := a.authenticate(r)
	if err != nil {
		return nil
	}
	return user
}

// currentUserID is the logged-in user's ID, or "" for guests.
func (a *Application) currentUserID(r *http.Request) string {
	if user := a.currentUser(r); user != nil {
		return user.ID
	}
	return ""
}

func (a *Application) render(w http.ResponseWriter, status int, page string, data map[string]any) {
	// Previews of links need whole addresses.
	picture, _ := data["Picture"].(string)
	if picture == "" {
		picture = "/static/img/share.png"
	}
	if strings.HasPrefix(picture, "/") {
		picture = strings.TrimRight(a.Accounts.SiteURL, "/") + picture
	}
	data["Picture"] = picture
	if err := a.Templates.Render(w, status, page, data); err != nil {
		a.serverError(w, err)
	}
}

// notFound renders the 404 page for browsers and a JSON 404 for API clients.
func (a *Application) notFound(w http.ResponseWriter, r *http.Request) {
	if !wantsHTML(r) {
		a.clientErrorJSON(w, http.StatusNotFound, "", "Not found.")
		return
	}
	a.render(w, http.StatusNotFound, "not_found.tmpl", a.pageData(r, ""))
}

// NotFoundHandler catches every path no other route matches.
func (a *Application) NotFoundHandler(w http.ResponseWriter, r *http.Request) {
	a.notFound(w, r)
}

func wantsHTML(r *http.Request) bool {
	return r.Header.Get("HX-Request") != "" || strings.Contains(r.Header.Get("Accept"), "text/html")
}

// safeNext accepts only same-site paths for post-login redirects, so a
// crafted ?next= can't send someone to another site.
func safeNext(next string) string {
	if !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") || strings.HasPrefix(next, "/\\") {
		return ""
	}
	return next
}

// pageEvent loads the event named by the {id} path segment, rendering the
// 404 page itself when there's no such event or the visitor may not see it.
func (a *Application) pageEvent(w http.ResponseWriter, r *http.Request) (*ticketing.Event, bool) {
	id := r.PathValue("id")
	if _, err := uuid.Parse(id); err != nil {
		a.notFound(w, r)
		return nil, false
	}
	event, err := a.Ticketing.Event(r.Context(), id, viewer(r, a.currentUserID(r)))
	if errors.Is(err, ticketing.ErrNotFound) {
		a.notFound(w, r)
		return nil, false
	}
	if err != nil {
		a.serverError(w, err)
		return nil, false
	}
	if event.IsPrivate() {
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("X-Robots-Tag", "noindex")
		w.Header().Set("Referrer-Policy", "same-origin")
	}
	return event, true
}

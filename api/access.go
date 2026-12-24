package api

import (
	"context"
	"crypto/subtle"
	"net/http"
	"net/url"

	"github.com/OlayiwolaSherrifSalawu/theTicketing.git/pkg/model"
)

func organizes(e *model.Event, userID string) bool {
	return userID != "" && e.OrganizerId != nil && *e.OrganizerId == userID
}

// invited reports whether the request carries the event's invite token.
func invited(r *http.Request, e *model.Event) bool {
	got := r.URL.Query().Get("invite")
	return got != "" && subtle.ConstantTimeCompare([]byte(got), []byte(e.InviteToken)) == 1
}

// canView is the one rule for who may see and book an event. Public events
// are open to all; a private one needs its organizer, its invite link, or
// a confirmed ticket. Callers answer "not found" when it says no, so a
// private event's existence isn't revealed.
func (a *Application) canView(ctx context.Context, r *http.Request, e *model.Event, userID string) (bool, error) {
	if !e.IsPrivate() || organizes(e, userID) || invited(r, e) {
		return true, nil
	}
	if userID == "" {
		return false, nil
	}
	return a.TheTicket.HasTicket(ctx, e.Id, userID)
}

// inviteQuery is "?invite=..." when the visitor arrived by invite link, so
// the page's own links and forms keep working for them.
func inviteQuery(r *http.Request, e *model.Event) string {
	if !e.IsPrivate() || !invited(r, e) {
		return ""
	}
	return "?" + url.Values{"invite": {e.InviteToken}}.Encode()
}

// inviteURL is the absolute link an organizer shares.
func (a *Application) inviteURL(r *http.Request, e *model.Event) string {
	scheme := "http"
	if r.TLS != nil || a.SecureCookies {
		scheme = "https"
	}
	return scheme + "://" + r.Host + "/event/" + e.Id + "?" + url.Values{"invite": {e.InviteToken}}.Encode()
}

// secretParams must not reach the logs: an invite token grants access, and
// coordinates say where someone is.
var secretParams = []string{"invite", "lat", "lng", "next"}

func loggableURI(u *url.URL) string {
	q := u.Query()
	hidden := false
	for _, k := range secretParams {
		if q.Has(k) {
			q.Set(k, "hidden")
			hidden = true
		}
	}
	if !hidden {
		return u.RequestURI()
	}
	return u.EscapedPath() + "?" + q.Encode()
}

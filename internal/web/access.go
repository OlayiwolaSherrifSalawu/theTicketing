package web

import (
	"net/http"
	"net/url"

	ticketing "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/ticketing/domain"
)

// viewer is whoever sent the request: the user, if logged in, and the invite
// token in the URL, if there is one.
func viewer(r *http.Request, userID string) ticketing.Viewer {
	return ticketing.Viewer{UserID: userID, Invite: r.URL.Query().Get("invite")}
}

// inviteQuery is "?invite=..." when the visitor arrived by invite link, so
// the page's own links and forms keep working for them.
func inviteQuery(r *http.Request, e *ticketing.Event) string {
	if !e.IsPrivate() || !e.Invited(viewer(r, "")) {
		return ""
	}
	return "?" + url.Values{"invite": {e.InviteToken}}.Encode()
}

// inviteURL is the absolute link an organizer shares.
func (a *Application) inviteURL(r *http.Request, e *ticketing.Event) string {
	scheme := "http"
	if r.TLS != nil || a.SecureCookies {
		scheme = "https"
	}
	return scheme + "://" + r.Host + "/event/" + e.Id + "?" + url.Values{"invite": {e.InviteToken}}.Encode()
}

// secretParams must not reach the logs: invite and password reset tokens
// grant access, and coordinates say where someone is.
var secretParams = []string{"invite", "token", "lat", "lng", "next"}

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

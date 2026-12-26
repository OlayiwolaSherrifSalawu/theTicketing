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

// shareURL is the absolute link to an event. For a private one it carries the
// invite token, so only give it to someone the event is open to.
func (a *Application) shareURL(r *http.Request, e *ticketing.Event) string {
	link := a.origin(r) + "/event/" + e.Id
	if e.IsPrivate() {
		link += "?" + url.Values{"invite": {e.InviteToken}}.Encode()
	}
	return link
}

// origin is the site's address as the visitor sees it.
func (a *Application) origin(r *http.Request) string {
	if r.TLS != nil || a.SecureCookies {
		return "https://" + r.Host
	}
	return "http://" + r.Host
}

// secretParams must not reach the logs: invite and password reset tokens and
// what Google sends back grant access, and coordinates say where someone is.
var secretParams = []string{"invite", "token", "code", "state", "lat", "lng", "next"}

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

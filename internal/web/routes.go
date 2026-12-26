package web

import (
	"net/http"
	"strings"
)

// Routes is the whole site, middleware included.
func (a *Application) Routes() http.Handler {
	mux := http.NewServeMux()
	auth := func(h http.HandlerFunc) http.Handler { return a.RequireAuthentication(h) }

	// JSON API — accounts.
	mux.HandleFunc("POST /createUser", a.CreateUserHandler)
	mux.HandleFunc("POST /login", a.LoginUser)
	mux.HandleFunc("POST /logout", a.LogoutHandler)
	mux.Handle("GET /me", auth(a.MeHandler))
	mux.Handle("DELETE /me", auth(a.DeleteMeHandler))

	// JSON API — events. Browsing is public; writing needs a login and,
	// for update/delete, ownership.
	mux.HandleFunc("GET /events", a.EventsHandler)
	mux.HandleFunc("GET /events/{id}", a.GetEventByID)
	mux.Handle("POST /events", auth(a.CreateEvent))
	mux.Handle("PUT /events/{id}", auth(a.UpdateEvent))
	mux.Handle("DELETE /events/{id}", auth(a.DeleteEvent))
	mux.Handle("GET /me/events", auth(a.MyEventsHandler))

	// JSON API — tickets.
	mux.Handle("POST /events/{id}/tickets", auth(a.BookTicketsHandler))
	mux.Handle("GET /me/tickets", auth(a.MyTicketsHandler))
	mux.Handle("DELETE /tickets/{id}", auth(a.CancelTicketHandler))

	// Web (server-rendered) routes. Named distinctly from the JSON API
	// routes above (/signup vs /createUser) so the two can evolve
	// independently without colliding.
	mux.HandleFunc("GET /signup", a.SignupPageHandler)
	mux.HandleFunc("POST /signup", a.SignupFormHandler)

	// POST /login is already taken by the JSON API above, so the htmx
	// target for the login form gets its own path.
	mux.HandleFunc("GET /login", a.LoginPageHandler)
	mux.HandleFunc("POST /login-form", a.LoginFormHandler)
	mux.HandleFunc("GET /forgot-password", a.resetting(a.ForgotPasswordPageHandler))
	mux.HandleFunc("POST /forgot-password", a.resetting(a.ForgotPasswordFormHandler))
	mux.HandleFunc("GET /reset-password", a.resetting(a.ResetPasswordPageHandler))
	mux.HandleFunc("POST /reset-password", a.resetting(a.ResetPasswordFormHandler))
	mux.HandleFunc("GET /auth/google", a.withGoogle(a.GoogleStartHandler))
	mux.HandleFunc("GET /auth/google/callback", a.withGoogle(a.GoogleCallbackHandler))
	mux.HandleFunc("GET /auth/google/finish", a.withGoogle(a.GoogleFinishPageHandler))
	mux.HandleFunc("POST /auth/google/finish", a.withGoogle(a.GoogleFinishFormHandler))
	mux.Handle("GET /account", auth(a.AccountPageHandler))
	mux.Handle("POST /account/delete", auth(a.DeleteAccountFormHandler))

	// "{$}" matches exactly "/" (not a subtree) so it doesn't swallow
	// every unmatched path as the homepage.
	mux.HandleFunc("GET /{$}", a.HomePageHandler)
	mux.HandleFunc("GET /terms", a.TermsPageHandler)
	mux.HandleFunc("GET /privacy", a.PrivacyPageHandler)
	mux.Handle("GET /dashboard", auth(a.BrowsePageHandler))
	mux.HandleFunc("GET /discover", a.DiscoverHandler)
	mux.Handle("GET /discover/add", auth(a.AddLinkPageHandler))
	mux.Handle("POST /discover/add", auth(a.AddLinkHandler))
	mux.Handle("POST /discover/add/details", auth(a.LinkDetailsHandler))
	mux.Handle("POST /discover/add/remove", auth(a.RemoveLinkHandler))
	mux.Handle("GET /discover/report", auth(a.ReportPageHandler))
	mux.Handle("POST /discover/report", auth(a.ReportLinkHandler))
	mux.Handle("GET /admin/links", auth(a.RequireAdmin(a.ReviewLinksHandler)))
	mux.Handle("POST /admin/links/keep", auth(a.RequireAdmin(a.KeepLinkHandler)))
	mux.Handle("POST /admin/links/remove", auth(a.RequireAdmin(a.BlockLinkHandler)))
	mux.HandleFunc("GET /events-partial", a.EventsPartialHandler)

	// Event and ticket pages. Singular /event/... keeps them apart from
	// the JSON API's /events/...; "new" is a literal, so it wins over {id}.
	mux.Handle("GET /event/new", auth(a.NewEventPageHandler))
	mux.Handle("POST /event/new", auth(a.CreateEventFormHandler))
	mux.HandleFunc("GET /event/{id}", a.EventPageHandler)
	mux.Handle("POST /event/{id}/book", auth(a.BookPageHandler))
	mux.Handle("GET /event/{id}/edit", auth(a.EditEventPageHandler))
	mux.Handle("POST /event/{id}/edit", auth(a.UpdateEventFormHandler))
	mux.Handle("POST /event/{id}/delete", auth(a.DeleteEventFormHandler))
	mux.Handle("POST /event/{id}/invite/reset", auth(a.ResetInviteHandler))
	mux.Handle("POST /event/{id}/invite", auth(a.InviteFriendHandler))
	mux.Handle("GET /friends", auth(a.FriendsPageHandler))
	mux.Handle("POST /friends/add", auth(a.AddFriendHandler))
	mux.Handle("POST /friends/accept", auth(a.AcceptFriendHandler()))
	mux.Handle("POST /friends/decline", auth(a.DeclineFriendHandler()))
	mux.Handle("POST /friends/remove", auth(a.RemoveFriendHandler()))
	mux.Handle("POST /friends/dismiss", auth(a.DismissInviteHandler()))
	mux.Handle("POST /friends/sharing", auth(a.SharePlansHandler))
	mux.Handle("GET /my/events", auth(a.MyEventsPageHandler))
	mux.Handle("GET /my/tickets", auth(a.MyTicketsPageHandler))
	mux.Handle("POST /tickets/{id}/cancel", auth(a.CancelTicketFormHandler))

	// Static assets: the Tailwind build, our script, vendored htmx, the font
	// and photos. No CDN dependency, works offline.
	mux.Handle("GET /static/", staticFiles(http.StripPrefix("/static/", http.FileServer(http.Dir("web/static")))))

	// Health check for the hosting platform.
	mux.HandleFunc("GET /healthz", a.HealthHandler)

	// Anything unmatched: the 404 page for browsers, JSON for API clients.
	mux.HandleFunc("/", a.NotFoundHandler)

	return a.RecoverPanic(a.XssProtection(a.LogMessage(mux)))
}

// staticFiles has browsers check for a new stylesheet or script on every
// visit, so a deploy never mixes new pages with old styles. Fonts and photos
// don't change under the same name, so those are kept for a month.
func staticFiles(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cache := "no-cache"
		if strings.HasPrefix(r.URL.Path, "/static/fonts/") || strings.HasPrefix(r.URL.Path, "/static/img/") {
			cache = "public, max-age=2592000"
		}
		w.Header().Set("Cache-Control", cache)
		next.ServeHTTP(w, r)
	})
}

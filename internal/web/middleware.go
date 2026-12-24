package web

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// userKey is where RequireAuthentication keeps the user ID in the context.
type userKey struct{}

func (a *Application) LogMessage(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a.InfoLogger.Printf("%s-%s, %s, %s", r.RemoteAddr, r.Proto, r.Method, loggableURI(r.URL))
		next.ServeHTTP(w, r)
	})
}

func (a *Application) XssProtection(next http.Handler) http.Handler {
	return http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-XSS-Protection", "1; mode=block")
			w.Header().Set("X-Frame-Options", "deny")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			next.ServeHTTP(w, r)
		})
}

// RecoverPanic turns a panic in any handler into a logged 500 instead of
// a dropped connection.
func (a *Application) RecoverPanic(next http.Handler) http.Handler {
	return http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if err := recover(); err != nil {
					if err == http.ErrAbortHandler {
						panic(err)
					}
					w.Header().Set("Connection", "close")
					a.serverError(w, fmt.Errorf("panic: %v", err))
				}
			}()
			next.ServeHTTP(w, r)
		})
}

func (a *Application) RequireAuthentication(next http.Handler) http.Handler {
	return http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			userID, ok := a.authenticate(r)
			if !ok {
				a.unauthorized(w, r)
				return
			}
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), userKey{}, userID)))
		})
}

// authenticate validates the request's JWT and returns the user ID in it.
func (a *Application) authenticate(r *http.Request) (string, bool) {
	raw := a.getToken(r)
	if raw == "" {
		return "", false
	}
	return a.Accounts.Tokens.Verify(raw)
}

// unauthorized sends people using the site to the login page, with a
// next= link back to where they were, and gives API clients a JSON 401.
func (a *Application) unauthorized(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("HX-Request") != "" {
		// htmx can't follow a 303 to a full page; ask it to navigate.
		back := r.URL.RequestURI()
		if cur, err := url.Parse(r.Header.Get("HX-Current-URL")); err == nil && cur.Path != "" {
			back = cur.RequestURI()
		}
		w.Header().Set("HX-Redirect", "/login?next="+url.QueryEscape(back))
		a.clientErrorJSON(w, http.StatusUnauthorized, "", "Authentication required.")
		return
	}
	if r.Method == http.MethodGet && strings.Contains(r.Header.Get("Accept"), "text/html") {
		http.Redirect(w, r, "/login?next="+url.QueryEscape(r.URL.RequestURI()), http.StatusSeeOther)
		return
	}
	a.clientErrorJSON(w, http.StatusUnauthorized, "", "Authentication required.")
}

// getToken returns the raw JWT from the Authorization header (API
// clients) or, failing that, the access cookie (browsers).
func (a *Application) getToken(r *http.Request) string {
	if auth := r.Header.Get("Authorization"); auth != "" {
		return strings.TrimPrefix(auth, "Bearer ")
	}
	if cookie, err := r.Cookie("access"); err == nil {
		return cookie.Value
	}
	return ""
}

func extractUserFromContext(ctx context.Context) (string, bool) {
	val, ok := ctx.Value(userKey{}).(string)
	return val, ok && val != ""
}

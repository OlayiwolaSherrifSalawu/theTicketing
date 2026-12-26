package web

import (
	"cmp"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"net/http"
	"net/url"
	"time"

	accountsapp "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/accounts/app"
	accounts "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/accounts/domain"
)

// Signing in with Google. The browser goes to Google and comes back to the
// callback. Someone new then chooses a username, and someone whose email
// address already has an account here proves it is theirs with its password.

const (
	googlePath = "/auth/google"

	tryCookie    = "google_try" // ties the callback to the browser that started
	tryLifetime  = 10 * time.Minute
	whoCookie    = "google_who" // who Google said it is, signed by us
	googleFailed = "google-failed"
)

// withGoogle hides the pages when Google sign-in isn't set up.
func (a *Application) withGoogle(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !a.Accounts.HasGoogle() {
			a.notFound(w, r)
			return
		}
		next(w, r)
	}
}

func (a *Application) googleCookie(name, value string, life time.Duration) *http.Cookie {
	c := a.accessCookie(value, int(life.Seconds()))
	c.Name, c.Path = name, googlePath
	if value == "" {
		c.MaxAge = -1
	}
	return c
}

// derived makes the values sent to Google from the one secret in the cookie,
// so that seeing one of them gives away none of the others.
func derived(secret, purpose string) string {
	sum := sha256.Sum256([]byte(purpose + ":" + secret))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func (a *Application) GoogleStartHandler(w http.ResponseWriter, r *http.Request) {
	secret := rand.Text()
	next := safeNext(r.URL.Query().Get("next"))
	http.SetCookie(w, a.googleCookie(tryCookie, url.Values{"s": {secret}, "next": {next}}.Encode(), tryLifetime))
	w.Header().Set("Cache-Control", "no-store")
	challenge := sha256.Sum256([]byte(derived(secret, "verifier")))
	http.Redirect(w, r, a.Accounts.Google.URL(derived(secret, "state"), derived(secret, "nonce"),
		base64.RawURLEncoding.EncodeToString(challenge[:])), http.StatusSeeOther)
}

func (a *Application) GoogleCallbackHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var try url.Values
	if c, err := r.Cookie(tryCookie); err == nil {
		try, _ = url.ParseQuery(c.Value)
	}
	http.SetCookie(w, a.googleCookie(tryCookie, "", 0))
	secret, next, q := try.Get("s"), safeNext(try.Get("next")), r.URL.Query()
	if secret == "" || subtle.ConstantTimeCompare([]byte(q.Get("state")), []byte(derived(secret, "state"))) != 1 {
		a.backToLogin(w, r, googleFailed, next)
		return
	}
	if q.Get("error") == "access_denied" {
		a.backToLogin(w, r, "", next)
		return
	}
	who, err := a.Accounts.Google.Identify(r.Context(), q.Get("code"), derived(secret, "nonce"), derived(secret, "verifier"))
	if err != nil {
		a.logError(err)
		a.backToLogin(w, r, googleFailed, next)
		return
	}
	token, err := a.Accounts.LogInWithGoogle(r.Context(), who)
	if errors.Is(err, accounts.ErrNotFound) {
		if token, err = a.Accounts.Tokens.IssueGoogle(who, next); err == nil {
			http.SetCookie(w, a.googleCookie(whoCookie, token, accountsapp.GoogleLifetime))
			http.Redirect(w, r, googlePath+"/finish", http.StatusSeeOther)
			return
		}
	}
	if err != nil {
		a.logError(err)
		a.backToLogin(w, r, googleFailed, next)
		return
	}
	a.keepLoggedIn(w, token)
	http.Redirect(w, r, cmp.Or(next, "/dashboard"), http.StatusSeeOther)
}

func (a *Application) backToLogin(w http.ResponseWriter, r *http.Request, msg, next string) {
	q := url.Values{}
	if msg != "" {
		q.Set("msg", msg)
	}
	if next != "" {
		q.Set("next", next)
	}
	target := "/login"
	if len(q) > 0 {
		target += "?" + q.Encode()
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}

// googleVisitor is who came back from Google in this browser, lately.
func (a *Application) googleVisitor(r *http.Request) (who accounts.GoogleUser, next string, ok bool) {
	c, err := r.Cookie(whoCookie)
	if err != nil {
		return who, "", false
	}
	who, next, ok = a.Accounts.Tokens.ReadGoogle(c.Value)
	return who, safeNext(next), ok
}

func (a *Application) GoogleFinishPageHandler(w http.ResponseWriter, r *http.Request) {
	who, _, ok := a.googleVisitor(r)
	if !ok {
		a.backToLogin(w, r, googleFailed, "")
		return
	}
	taken, err := a.Accounts.EmailInUse(r.Context(), who.EmailAddress)
	if err != nil {
		a.serverError(w, err)
		return
	}
	a.render(w, http.StatusOK, "google.tmpl", map[string]any{
		"Email": who.EmailAddress, "HasAccount": taken, "Username": who.SuggestedUserName(),
		"CanReset": a.Accounts.CanReset(), "Soon": a.soon(r),
	})
}

// GoogleFinishFormHandler opens an account with the username chosen, or
// connects Google to the account with the same address, and logs in.
func (a *Application) GoogleFinishFormHandler(w http.ResponseWriter, r *http.Request) {
	who, next, ok := a.googleVisitor(r)
	if !ok {
		w.Header().Set("HX-Redirect", "/login?msg="+googleFailed)
		return
	}
	var input dto
	status, message := http.StatusBadRequest, "Something was wrong with the form. Please try again."
	done := "/events?msg=welcome"
	token, taken := "", false
	err := decodeJSON(w, r, &input, authBodyLimit)
	if err == nil {
		// Already done, for example in another tab: just log in.
		token, err = a.Accounts.LogInWithGoogle(r.Context(), who)
		if errors.Is(err, accounts.ErrNotFound) {
			if taken, err = a.Accounts.EmailInUse(r.Context(), who.EmailAddress); err == nil && taken {
				done = "/dashboard?msg=google-connected"
				token, err = a.Accounts.ConnectGoogle(r.Context(), who, input.Password)
			} else if err == nil {
				token, err = a.Accounts.SignUpWithGoogle(r.Context(), who, input.UserName)
				taken = errors.Is(err, accounts.ErrEmailTaken) // just now
			}
		}
		if err != nil {
			switch status = a.formFault(w, err); status {
			case http.StatusInternalServerError:
				message = "Something went wrong on our side. Please try again in a few minutes."
			case http.StatusUnauthorized:
				message = "Incorrect password."
			default:
				_, fault, _ := clientFault(err)
				message = fault.Message
			}
		}
	}
	if err != nil {
		data := map[string]any{"Email": who.EmailAddress, "HasAccount": taken, "Username": input.UserName,
			"CanReset": a.Accounts.CanReset(), "Error": message}
		if err := a.Templates.RenderPartial(w, status, "google.tmpl", "google_form", data); err != nil {
			a.serverError(w, err)
		}
		return
	}
	http.SetCookie(w, a.googleCookie(whoCookie, "", 0))
	a.keepLoggedIn(w, token)
	w.Header().Set("HX-Redirect", cmp.Or(next, done))
}

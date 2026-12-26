package web

import (
	"cmp"
	"errors"
	"net/http"

	accounts "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/accounts/domain"
	ticketing "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/ticketing/domain"
)

// The sign-up and login pages, and the terms people agree to. Their forms post JSON, like API clients do.

func (a *Application) LoginPageHandler(w http.ResponseWriter, r *http.Request) {
	next := safeNext(r.URL.Query().Get("next"))
	if a.currentUser(r) != nil {
		http.Redirect(w, r, cmp.Or(next, "/events"), http.StatusSeeOther)
		return
	}
	a.render(w, http.StatusOK, "login.tmpl", map[string]any{
		"Next": next, "CanReset": a.Accounts.CanReset(), "Flash": flashMessages[r.URL.Query().Get("msg")],
		"Soon": a.soon(r), "Google": a.Accounts.HasGoogle(),
	})
}

// soon is the next few events, listed beside the sign-up and login forms. It
// is decoration, so the forms still work when it can't be loaded.
func (a *Application) soon(r *http.Request) []EventCard {
	events, err := a.Ticketing.List(r.Context(), ticketing.Filter{Upcoming: true, Limit: 4})
	if err != nil {
		a.logError(err)
		return nil
	}
	return buildEventCards(events)
}

// LoginFormHandler logs in and sends the browser on to next. A wrong password
// and an unknown email show the same message, so it can't be used to find out
// who has an account.
func (a *Application) LoginFormHandler(w http.ResponseWriter, r *http.Request) {
	var input struct {
		dto
		Next string `json:"next"`
	}
	status, message, token := http.StatusBadRequest, "Incorrect email or password.", ""
	err := decodeJSON(w, r, &input, authBodyLimit)
	next := safeNext(input.Next)
	if err == nil {
		if token, err = a.Accounts.LogIn(r.Context(), input.EmailAddress, input.Password); err != nil {
			if status = a.formFault(w, err); status == http.StatusInternalServerError {
				message = "We couldn't log you in because of a problem on our side. Please try again in a few minutes."
			}
		}
	}
	if err != nil {
		data := map[string]any{"Email": input.EmailAddress, "Error": message, "Next": next}
		if err := a.Templates.RenderPartial(w, status, "login.tmpl", "login_form", data); err != nil {
			a.serverError(w, err)
		}
		return
	}
	a.keepLoggedIn(w, token)
	w.Header().Set("HX-Redirect", cmp.Or(next, "/dashboard"))
	w.WriteHeader(http.StatusOK)
}

func (a *Application) SignupPageHandler(w http.ResponseWriter, r *http.Request) {
	next := safeNext(r.URL.Query().Get("next"))
	if a.currentUser(r) != nil {
		http.Redirect(w, r, cmp.Or(next, "/events"), http.StatusSeeOther)
		return
	}
	a.render(w, http.StatusOK, "signup.tmpl", map[string]any{"Next": next, "Soon": a.soon(r), "Google": a.Accounts.HasGoogle()})
}

// SignupFormHandler creates an account, logs it in and sends the browser on
// to next. A form with a mistake comes back as the member left it, without
// the passwords.
func (a *Application) SignupFormHandler(w http.ResponseWriter, r *http.Request) {
	var input struct {
		dto
		ConfirmPassword string `json:"confirmPassword"`
		Next            string `json:"next"`
	}
	status, fault := http.StatusBadRequest, fieldError("", "Request body must be valid JSON.")
	err := decodeJSON(w, r, &input, authBodyLimit)
	next := safeNext(input.Next)
	if err == nil && input.Password != input.ConfirmPassword {
		err = errPasswordsDiffer
		status, fault = http.StatusUnprocessableEntity, fieldError("confirmPassword", "Passwords don't match.")
	} else if err == nil {
		if _, err = a.Accounts.SignUp(r.Context(), accounts.SignUp(input.dto)); err != nil {
			var ok bool
			if status, fault, ok = clientFault(err); !ok {
				status = a.formFault(w, err)
				fault = fieldError("", "Something went wrong creating your account. Please try again.")
			}
		}
	}
	if err != nil {
		data := map[string]any{"Username": input.UserName, "Email": input.EmailAddress, "Next": next}
		if fault.Field == "" {
			data["Error"] = fault.Message
		} else {
			data["Errors"] = map[string]string{fault.Field: fault.Message}
		}
		if err := a.Templates.RenderPartial(w, status, "signup.tmpl", "signup_form", data); err != nil {
			a.serverError(w, err)
		}
		return
	}
	token, err := a.Accounts.LogIn(r.Context(), input.EmailAddress, input.Password)
	if err != nil {
		// The account exists, so they can still log in themselves.
		a.logError(err)
		w.Header().Set("HX-Redirect", "/login")
		return
	}
	a.keepLoggedIn(w, token)
	w.Header().Set("HX-Redirect", cmp.Or(next, "/events?msg=welcome"))
}

var errPasswordsDiffer = errors.New("the two passwords differ")

// formFault is the status for a failed form. When the fault is ours it logs
// the cause, and marks the reply so the page shows it despite the 500.
func (a *Application) formFault(w http.ResponseWriter, err error) int {
	status, _, ok := clientFault(err)
	if !ok {
		a.logError(err)
		w.Header().Set("X-Form-Error", "true")
		return http.StatusInternalServerError
	}
	return status
}

func (a *Application) TermsPageHandler(w http.ResponseWriter, r *http.Request) {
	a.policyPage(w, r, "terms.tmpl")
}

func (a *Application) PrivacyPageHandler(w http.ResponseWriter, r *http.Request) {
	a.policyPage(w, r, "privacy.tmpl")
}

func (a *Application) policyPage(w http.ResponseWriter, r *http.Request, page string) {
	data := a.pageData(r, "")
	data["Contact"] = a.ContactEmail
	data["CanReset"] = a.Accounts.CanReset()
	data["Google"] = a.Accounts.HasGoogle()
	a.render(w, http.StatusOK, page, data)
}

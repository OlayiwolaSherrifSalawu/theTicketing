package web

import (
	"cmp"
	"net/http"

	accounts "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/accounts/domain"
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
	})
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
	if a.currentUser(r) != nil {
		http.Redirect(w, r, "/events", http.StatusSeeOther)
		return
	}
	a.render(w, http.StatusOK, "signup.tmpl", map[string]any{})
}

// SignupFormHandler creates an account and sends the browser to log in. A
// form with a mistake comes back as the member left it, without the password.
func (a *Application) SignupFormHandler(w http.ResponseWriter, r *http.Request) {
	var input dto
	status, fault := http.StatusBadRequest, fieldError("", "Request body must be valid JSON.")
	err := decodeJSON(w, r, &input, authBodyLimit)
	if err == nil {
		if _, err = a.Accounts.SignUp(r.Context(), accounts.SignUp(input)); err != nil {
			var ok bool
			if status, fault, ok = clientFault(err); !ok {
				status = a.formFault(w, err)
				fault = fieldError("", "Something went wrong creating your account. Please try again.")
			}
		}
	}
	if err != nil {
		data := map[string]any{"Username": input.UserName, "Email": input.EmailAddress}
		if fault.Field == "password" {
			data["PasswordError"] = fault.Message
		} else {
			data["Error"] = fault.Message
		}
		if err := a.Templates.RenderPartial(w, status, "signup.tmpl", "signup_form", data); err != nil {
			a.serverError(w, err)
		}
		return
	}
	w.Header().Set("HX-Redirect", "/login")
	w.WriteHeader(http.StatusOK)
}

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
	a.render(w, http.StatusOK, page, data)
}

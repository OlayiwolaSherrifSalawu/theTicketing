package web

import (
	"errors"
	"net/http"

	accounts "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/accounts/domain"
)

// Asking for a password reset link, and choosing a new password with it.

// resetting hides the reset pages when the site can't send email, and keeps
// the token in their address from being cached or sent to other sites.
func (a *Application) resetting(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !a.Accounts.CanReset() {
			a.notFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		next(w, r)
	}
}

func (a *Application) ForgotPasswordPageHandler(w http.ResponseWriter, r *http.Request) {
	a.render(w, http.StatusOK, "forgot_password.tmpl", map[string]any{})
}

// ForgotPasswordFormHandler answers the same whether or not the address has
// an account, so it can't be used to find out who does.
func (a *Application) ForgotPasswordFormHandler(w http.ResponseWriter, r *http.Request) {
	var input dto
	status, data := http.StatusOK, map[string]any{}
	if err := decodeJSON(w, r, &input, authBodyLimit); err != nil || input.EmailAddress == "" {
		status, data["Error"] = http.StatusBadRequest, "Enter your email address."
	} else if err := a.Accounts.RequestReset(r.Context(), input.EmailAddress); err != nil {
		status = a.formFault(w, err)
		data["Error"] = "Something went wrong on our side. Please try again in a few minutes."
	} else {
		data["Sent"] = true
	}
	data["Email"] = input.EmailAddress
	if err := a.Templates.RenderPartial(w, status, "forgot_password.tmpl", "forgot_password_form", data); err != nil {
		a.serverError(w, err)
	}
}

func (a *Application) ResetPasswordPageHandler(w http.ResponseWriter, r *http.Request) {
	token := r.URL.Query().Get("token")
	status, data := http.StatusOK, map[string]any{"Token": token}
	if err := a.Accounts.CheckReset(r.Context(), token); errors.Is(err, accounts.ErrBadReset) {
		status, data["Expired"] = http.StatusUnprocessableEntity, true
	} else if err != nil {
		a.serverError(w, err)
		return
	}
	a.render(w, status, "reset_password.tmpl", data)
}

func (a *Application) ResetPasswordFormHandler(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Token    string `json:"token"`
		Password string `json:"password"`
	}
	status, data := http.StatusBadRequest, map[string]any{"Error": "Enter a new password."}
	err := decodeJSON(w, r, &input, authBodyLimit)
	if err == nil {
		err = a.Accounts.ResetPassword(r.Context(), input.Token, input.Password)
		if err == nil {
			http.SetCookie(w, a.accessCookie("", -1))
			w.Header().Set("HX-Redirect", "/login?msg=password-reset")
			w.WriteHeader(http.StatusOK)
			return
		}
		data["Expired"] = errors.Is(err, accounts.ErrBadReset)
		if s, fault, ok := clientFault(err); ok {
			status, data["Error"] = s, fault.Message
		} else {
			status, data["Error"] = a.formFault(w, err), "Something went wrong and your password was not changed. Please try again."
		}
	}
	data["Token"] = input.Token
	if err := a.Templates.RenderPartial(w, status, "reset_password.tmpl", "reset_password_form", data); err != nil {
		a.serverError(w, err)
	}
}

package web

import (
	"cmp"
	"net/http"
	"time"

	accounts "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/accounts/domain"
)

// The account page, and deleting an account from it or through the API.

func (a *Application) AccountPageHandler(w http.ResponseWriter, r *http.Request) {
	userID, _ := extractUserFromContext(r.Context())
	events, err := a.Ticketing.OrganizedBy(r.Context(), userID)
	if err != nil {
		a.serverError(w, err)
		return
	}
	upcoming, sold, now := 0, 0, time.Now()
	for _, e := range events {
		if !e.Started(now) {
			upcoming++
			sold += e.Sold()
		}
	}
	data := a.pageData(r, "account")
	data["Upcoming"], data["Sold"] = upcoming, sold
	a.render(w, http.StatusOK, "account.tmpl", data)
}

// DeleteAccountFormHandler deletes the account and logs the browser out. A
// wrong password (or email address, for members without one) brings the form back with a message.
func (a *Application) DeleteAccountFormHandler(w http.ResponseWriter, r *http.Request) {
	status, fault := http.StatusBadRequest, fieldError("", "Something was wrong with the form. Please try again.")
	user := a.currentUser(r)
	confirm, err := deleteConfirmation(w, r)
	if err == nil {
		if err = a.Accounts.Delete(r.Context(), user.ID, confirm); err != nil {
			var ok bool
			if status, fault, ok = clientFault(err); !ok {
				status = a.formFault(w, err)
				fault = fieldError("", "Something went wrong and your account was not deleted. Please try again.")
			} else if status == http.StatusUnauthorized {
				fault = fieldError("", wrongConfirmation(user))
			}
		}
	}
	if err != nil {
		if err := a.Templates.RenderPartial(w, status, "account.tmpl", "delete_account_form", map[string]any{"User": user, "Error": fault.Message}); err != nil {
			a.serverError(w, err)
		}
		return
	}
	http.SetCookie(w, a.accessCookie("", -1))
	w.Header().Set("HX-Redirect", "/?msg=account-deleted")
	w.WriteHeader(http.StatusOK)
}

// DeleteMeHandler deletes the caller's account. The body must repeat the
// password, so a stolen token alone can't do it. Members who only sign in
// with Google have none, and repeat their email address instead.
func (a *Application) DeleteMeHandler(w http.ResponseWriter, r *http.Request) {
	confirm, err := deleteConfirmation(w, r)
	if err != nil {
		a.clientErrorJSON(w, http.StatusBadRequest, "", "Request body must be valid JSON.")
		return
	}
	user := a.currentUser(r)
	if err := a.Accounts.Delete(r.Context(), user.ID, confirm); err != nil {
		if status, _, _ := clientFault(err); status == http.StatusUnauthorized {
			field := "password"
			if !user.HasPassword() {
				field = "emailAddress"
			}
			a.clientErrorJSON(w, status, field, wrongConfirmation(user))
			return
		}
		a.storeError(w, err)
		return
	}
	http.SetCookie(w, a.accessCookie("", -1))
	w.WriteHeader(http.StatusNoContent)
}

func wrongConfirmation(u *accounts.User) string {
	if u.HasPassword() {
		return "Incorrect password."
	}
	return "That isn't the email address of this account."
}

func deleteConfirmation(w http.ResponseWriter, r *http.Request) (string, error) {
	var input struct {
		Password     string `json:"password"`
		EmailAddress string `json:"emailAddress"`
	}
	err := decodeJSON(w, r, &input, authBodyLimit)
	return cmp.Or(input.Password, input.EmailAddress), err
}

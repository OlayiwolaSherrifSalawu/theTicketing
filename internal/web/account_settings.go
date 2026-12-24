package web

import (
	"net/http"
	"time"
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
// wrong password brings the form back with a message.
func (a *Application) DeleteAccountFormHandler(w http.ResponseWriter, r *http.Request) {
	status, fault := http.StatusBadRequest, fieldError("", "Enter your password.")
	password, err := deletePassword(w, r)
	if err == nil {
		userID, _ := extractUserFromContext(r.Context())
		if err = a.Accounts.Delete(r.Context(), userID, password); err != nil {
			var ok bool
			if status, fault, ok = clientFault(err); !ok {
				status = a.formFault(w, err)
				fault = fieldError("", "Something went wrong and your account was not deleted. Please try again.")
			} else if status == http.StatusUnauthorized {
				fault = fieldError("", "Incorrect password.")
			}
		}
	}
	if err != nil {
		if err := a.Templates.RenderPartial(w, status, "account.tmpl", "delete_account_form", map[string]any{"Error": fault.Message}); err != nil {
			a.serverError(w, err)
		}
		return
	}
	http.SetCookie(w, a.accessCookie("", -1))
	w.Header().Set("HX-Redirect", "/?msg=account-deleted")
	w.WriteHeader(http.StatusOK)
}

// DeleteMeHandler deletes the caller's account. The body must repeat the
// password, so a stolen token alone can't do it.
func (a *Application) DeleteMeHandler(w http.ResponseWriter, r *http.Request) {
	password, err := deletePassword(w, r)
	if err != nil {
		a.clientErrorJSON(w, http.StatusBadRequest, "", "Request body must be valid JSON.")
		return
	}
	userID, _ := extractUserFromContext(r.Context())
	if err := a.Accounts.Delete(r.Context(), userID, password); err != nil {
		if status, _, _ := clientFault(err); status == http.StatusUnauthorized {
			a.clientErrorJSON(w, status, "password", "Incorrect password.")
			return
		}
		a.storeError(w, err)
		return
	}
	http.SetCookie(w, a.accessCookie("", -1))
	w.WriteHeader(http.StatusNoContent)
}

func deletePassword(w http.ResponseWriter, r *http.Request) (string, error) {
	var input struct {
		Password string `json:"password"`
	}
	err := decodeJSON(w, r, &input, authBodyLimit)
	return input.Password, err
}

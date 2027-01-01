package web

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"runtime/debug"

	accounts "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/accounts/domain"
	ticketing "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/ticketing/domain"
)

type apiError struct {
	Field   string `json:"field,omitempty"`
	Message string `json:"error"`
}

func (e *apiError) Error() string { return e.Message }

func fieldError(field, message string) *apiError {
	return &apiError{Field: field, Message: message}
}

func (a *Application) clientErrorJSON(w http.ResponseWriter, status int, field, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(apiError{Field: field, Message: message})
}

// serverError logs the cause with a stack trace and sends a generic 500:
// internals must never reach the user.
func (a *Application) serverError(w http.ResponseWriter, err error) {
	a.logError(err)
	http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
}

func (a *Application) logError(err error) {
	a.ErroMessage.Output(3, fmt.Sprintf("%s \n %s", err.Error(), debug.Stack()))
}

// clientFault maps the domains' errors to a status and a message for the
// user. It is false for anything that is our fault instead of theirs.
func clientFault(err error) (int, *apiError, bool) {
	var badAccount *accounts.InvalidError
	var badEvent *ticketing.InvalidError
	fault := func(status int, field, message string) (int, *apiError, bool) {
		return status, fieldError(field, message), true
	}
	switch {
	case errors.As(err, &badAccount):
		return fault(http.StatusUnprocessableEntity, badAccount.Field, badAccount.Message)
	case errors.As(err, &badEvent):
		return fault(http.StatusUnprocessableEntity, badEvent.Field, badEvent.Message)
	case errors.Is(err, ticketing.ErrBadQuantity):
		return fault(http.StatusUnprocessableEntity, "quantity",
			fmt.Sprintf("Quantity must be between %d and %d.", ticketing.MinPerBooking, ticketing.MaxPerBooking))
	case errors.Is(err, ticketing.ErrNotFound), errors.Is(err, accounts.ErrNotFound):
		return fault(http.StatusNotFound, "", "Not found.")
	case errors.Is(err, ticketing.ErrForbidden):
		return fault(http.StatusForbidden, "", "You don't have permission to change this.")
	case errors.Is(err, accounts.ErrBadCredentials):
		return fault(http.StatusUnauthorized, "", "Incorrect email or password.")
	case errors.Is(err, accounts.ErrBadReset):
		return fault(http.StatusUnprocessableEntity, "", "This link has expired or was already used.")
	case errors.Is(err, accounts.ErrIsModerator):
		return fault(http.StatusConflict, "", "This account reviews reported links, so it can't be deleted.")
	case errors.Is(err, accounts.ErrEmailTaken):
		return fault(http.StatusConflict, "emailAddress", "An account with this email already exists.")
	case errors.Is(err, accounts.ErrUserNameTaken):
		return fault(http.StatusConflict, "userName", "This username is taken.")
	case errors.Is(err, ticketing.ErrSoldOut):
		return fault(http.StatusConflict, "quantity", "Not enough tickets left.")
	case errors.Is(err, ticketing.ErrEventStarted):
		return fault(http.StatusUnprocessableEntity, "", "This event has already started.")
	case errors.Is(err, ticketing.ErrSample):
		return fault(http.StatusUnprocessableEntity, "", "This is a sample event, so it can't be booked.")
	case errors.Is(err, ticketing.ErrCapacityTooLow):
		return fault(http.StatusConflict, "totalCapacity", "Capacity can't be lower than the tickets already sold.")
	case errors.Is(err, ticketing.ErrAlreadyCancelled):
		return fault(http.StatusConflict, "", "This ticket is already cancelled.")
	}
	return 0, nil, false
}

// storeError sends a client's own mistake as a JSON error, and treats
// anything else as a server error.
func (a *Application) storeError(w http.ResponseWriter, err error) {
	if status, e, ok := clientFault(err); ok {
		a.clientErrorJSON(w, status, e.Field, e.Message)
		return
	}
	a.serverError(w, err)
}

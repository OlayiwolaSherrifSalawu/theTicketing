package api

import (
	"errors"
	"net/http"
	"time"

	accountsapp "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/accounts/app"
	accounts "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/accounts/domain"
)

const (
	authBodyLimit = 4 << 10
	dbTimeout     = 3 * time.Second
)

type dto struct {
	UserName     string `json:"userName"`
	EmailAddress string `json:"emailAddress"`
	Password     string `json:"password"`
}

// userJSON is an account as the API sends it: never with the password hash.
type userJSON struct {
	ID           string    `json:"id"`
	UserName     string    `json:"userName"`
	EmailAddress string    `json:"emailAddress"`
	TimeStamp    time.Time `json:"timeStamp"`
}

func newUserJSON(u *accounts.User) userJSON {
	return userJSON{u.ID, u.UserName, u.EmailAddress, u.CreatedAt}
}

// CreateUserHandler registers a user. 201 with the user on success, 422
// on invalid input, 409 when the email or username is taken.
func (a *Application) CreateUserHandler(w http.ResponseWriter, r *http.Request) {
	var input dto
	if err := decodeJSON(w, r, &input, authBodyLimit); err != nil {
		a.clientErrorJSON(w, http.StatusBadRequest, "", "Request body must be valid JSON.")
		return
	}
	user, err := a.Accounts.SignUp(r.Context(), accounts.SignUp(input))
	var invalid *accounts.InvalidError
	if errors.As(err, &invalid) {
		a.clientErrorJSON(w, http.StatusUnprocessableEntity, invalid.Field, invalid.Message)
		return
	}
	if err != nil {
		a.storeError(w, err)
		return
	}
	if err := writeJSON(w, http.StatusCreated, newUserJSON(user)); err != nil {
		a.ErroMessage.Println(err)
	}
}

// LoginUser checks credentials, sets the httpOnly access cookie and also
// returns the token in the body for API clients that use the
// Authorization header instead.
func (a *Application) LoginUser(w http.ResponseWriter, r *http.Request) {
	var input dto
	if err := decodeJSON(w, r, &input, authBodyLimit); err != nil {
		a.clientErrorJSON(w, http.StatusBadRequest, "", "Request body must be valid JSON.")
		return
	}
	token, err := a.Accounts.LogIn(r.Context(), input.EmailAddress, input.Password)
	if errors.Is(err, accounts.ErrBadCredentials) {
		a.clientErrorJSON(w, http.StatusUnauthorized, "", "Incorrect email or password.")
		return
	}
	if err != nil {
		a.serverError(w, err)
		return
	}
	// The cookie must be set before the body is written: headers are
	// frozen once the first byte goes out.
	http.SetCookie(w, a.accessCookie(token, int(accountsapp.TokenLifetime.Seconds())))
	if err := writeJSON(w, http.StatusOK, map[string]string{"token": token}); err != nil {
		a.ErroMessage.Println(err)
	}
}

// LogoutHandler clears the access cookie. JWTs are stateless, so a token
// a client kept elsewhere stays valid until it expires.
func (a *Application) LogoutHandler(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, a.accessCookie("", -1))
	if r.Header.Get("HX-Request") != "" {
		w.Header().Set("HX-Redirect", "/")
	}
	w.WriteHeader(http.StatusNoContent)
}

// MeHandler returns the logged-in user.
func (a *Application) MeHandler(w http.ResponseWriter, r *http.Request) {
	userID, _ := extractUserFromContext(r.Context())
	user, err := a.Accounts.User(r.Context(), userID)
	if err != nil {
		a.storeError(w, err)
		return
	}
	if err := writeJSON(w, http.StatusOK, newUserJSON(user)); err != nil {
		a.ErroMessage.Println(err)
	}
}

func (a *Application) accessCookie(value string, maxAge int) *http.Cookie {
	return &http.Cookie{
		Name:     "access",
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		Secure:   a.SecureCookies,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	}
}

package server

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	accounts "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/accounts/domain"
	"github.com/google/uuid"
)

// pretendGoogle signs in whoever the test says, if the site proves that it is
// the one that started.
type pretendGoogle struct {
	who              accounts.GoogleUser
	nonce, challenge string
}

func (g *pretendGoogle) URL(state, nonce, challenge string) string {
	g.nonce, g.challenge = nonce, challenge
	return "https://google.example/?state=" + state
}

func (g *pretendGoogle) Identify(_ context.Context, code, nonce, verifier string) (accounts.GoogleUser, error) {
	sum := sha256.Sum256([]byte(verifier))
	if code != "good" || nonce != g.nonce || base64.RawURLEncoding.EncodeToString(sum[:]) != g.challenge {
		return accounts.GoogleUser{}, errors.New("refused")
	}
	return g.who, nil
}

func TestGoogleSignIn(t *testing.T) {
	app, db := openApp(t)
	var logs strings.Builder
	app.InfoLogger.SetOutput(&logs)
	app.ErroMessage.SetOutput(io.Discard)
	app.SecureCookies = false
	app.Accounts.Google = nil
	srv := httptest.NewServer(app.Routes())
	defer srv.Close()
	ctx := context.Background()

	newBrowser := func() *http.Client {
		jar, _ := cookiejar.New(nil)
		return &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	do := func(b *http.Client, method, path, body string) (*http.Response, string) {
		t.Helper()
		req, _ := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
		req.Header.Set("Accept", "text/html")
		resp, err := b.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		page, _ := io.ReadAll(resp.Body)
		return resp, string(page)
	}
	expect := func(what string, got, want any) {
		t.Helper()
		if got != want {
			t.Errorf("%s = %v, want %v", what, got, want)
		}
	}
	has := func(what, page string, want bool, part string) {
		t.Helper()
		if strings.Contains(page, part) != want {
			t.Errorf("%s: contains %q = %v, want %v", what, part, !want, want)
		}
	}

	// Off until it is set up.
	b := newBrowser()
	resp, _ := do(b, "GET", "/auth/google", "")
	expect("start without a client", resp.StatusCode, 404)
	_, page := do(b, "GET", "/login", "")
	has("login page", page, false, "/auth/google")

	google := &pretendGoogle{}
	app.Accounts.Google = google
	for _, path := range []string{"/login", "/signup"} {
		_, page = do(b, "GET", path+"?next=/my/tickets", "")
		has(path, page, true, "/auth/google?next=%2fmy%2ftickets")
	}

	// signIn goes to Google and comes back, and returns where that leads.
	signIn := func(b *http.Client, next string) string {
		t.Helper()
		resp, _ := do(b, "GET", "/auth/google?next="+url.QueryEscape(next), "")
		at, err := url.Parse(resp.Header.Get("Location"))
		if err != nil || at.Host != "google.example" {
			t.Fatalf("start leads to %q", resp.Header.Get("Location"))
		}
		resp, _ = do(b, "GET", "/auth/google/callback?code=good&state="+at.Query().Get("state"), "")
		return resp.Header.Get("Location")
	}
	me := func(b *http.Client) string {
		t.Helper()
		resp, page := do(b, "GET", "/me", "")
		if resp.StatusCode != http.StatusOK {
			return ""
		}
		return page
	}
	const failed = "/login?msg=google-failed"
	id := uuid.NewString()
	person := accounts.GoogleUser{ID: "g-" + id, EmailAddress: id + "@example.com", Name: "Ada Obi"}
	t.Cleanup(func() { db.Exec("DELETE FROM users WHERE email_address LIKE $1", "%"+id+"@example.com") })
	google.who = person

	// Replies that this browser didn't ask for, or that Google won't vouch for.
	resp, _ = do(newBrowser(), "GET", "/auth/google/callback?code=good&state=x", "")
	expect("callback out of nowhere", resp.Header.Get("Location"), failed)
	do(b, "GET", "/auth/google", "")
	resp, _ = do(b, "GET", "/auth/google/callback?code=good&state=x", "")
	expect("wrong state", resp.Header.Get("Location"), failed)
	resp, _ = do(b, "GET", "/auth/google", "")
	at, _ := url.Parse(resp.Header.Get("Location"))
	state := at.Query().Get("state")
	resp, _ = do(newBrowser(), "GET", "/auth/google/callback?code=good&state="+state, "")
	expect("someone else's state", resp.Header.Get("Location"), failed)
	resp, _ = do(b, "GET", "/auth/google/callback?code=bad&state="+state, "")
	expect("bad code", resp.Header.Get("Location"), failed)
	resp, _ = do(b, "GET", "/auth/google/callback?code=good&state="+state, "")
	expect("state used twice", resp.Header.Get("Location"), failed)
	resp, _ = do(b, "GET", "/auth/google?next=/my/tickets", "")
	at, _ = url.Parse(resp.Header.Get("Location"))
	resp, _ = do(b, "GET", "/auth/google/callback?error=access_denied&state="+at.Query().Get("state"), "")
	expect("cancelled at Google", resp.Header.Get("Location"), "/login?next=%2Fmy%2Ftickets")
	resp, _ = do(b, "GET", "/auth/google/finish", "")
	expect("finish page without signing in", resp.Header.Get("Location"), failed)
	resp, _ = do(b, "POST", "/auth/google/finish", `{"userName":"ada"}`)
	expect("finish form without signing in", resp.Header.Get("HX-Redirect"), failed)
	expect("logged in by any of that", me(b), "")

	// Someone new chooses a username.
	expect("new person goes to", signIn(b, "/my/tickets"), "/auth/google/finish")
	_, page = do(b, "GET", "/auth/google/finish", "")
	has("finish page", page, true, person.EmailAddress)
	has("finish page suggests a name", page, true, `value="adaobi"`)
	has("finish page asks for no password", page, false, `type="password"`)
	expect("logged in before choosing", me(b), "")
	resp, page = do(b, "POST", "/auth/google/finish", `{"userName":"a"}`)
	expect("short username", resp.StatusCode, 422)
	has("short username", page, true, "3–50 characters")
	name := "g-" + id[:12]
	resp, _ = do(b, "POST", "/auth/google/finish", `{"userName":"`+name+`"}`)
	expect("goes on to", resp.Header.Get("HX-Redirect"), "/my/tickets")
	has("me", me(b), true, name)
	_, page = do(b, "GET", "/account", "")
	has("account page", page, true, "Google</dd>")
	has("account page", page, true, "Enter your email address to confirm")

	// From then on it is one step, even after changing address at Google.
	b = newBrowser()
	google.who.EmailAddress = "moved-" + person.EmailAddress
	expect("coming back", signIn(b, "https://evil.example/"), "/dashboard")
	has("me", me(b), true, person.EmailAddress)
	if _, err := app.Accounts.LogIn(ctx, person.EmailAddress, "-"); !errors.Is(err, accounts.ErrBadCredentials) {
		t.Errorf("logging in with the placeholder password: %v", err)
	}

	// An address that has an account here isn't proof enough: whoever opened
	// it never had to show that the address was theirs.
	const password = "plum-kettle-42"
	owner, err := app.Accounts.SignUp(ctx, accounts.SignUp{UserName: "o-" + id[:12], EmailAddress: "o" + person.EmailAddress, Password: password})
	if err != nil {
		t.Fatal(err)
	}
	google.who = accounts.GoogleUser{ID: "h-" + id, EmailAddress: owner.EmailAddress, Name: "Ola"}
	b = newBrowser()
	expect("address in use goes to", signIn(b, ""), "/auth/google/finish")
	expect("logged in without the password", me(b), "")
	_, page = do(b, "GET", "/auth/google/finish", "")
	has("finish page", page, true, "You already have an account")
	resp, page = do(b, "POST", "/auth/google/finish", `{"password":"wrong","userName":"sneaky-`+id[:8]+`"}`)
	expect("wrong password", resp.StatusCode, 401)
	has("wrong password", page, true, "Incorrect password.")
	expect("still not logged in", signIn(newBrowser(), ""), "/auth/google/finish")
	resp, _ = do(b, "POST", "/auth/google/finish", `{"password":"`+password+`"}`)
	expect("connected", resp.Header.Get("HX-Redirect"), "/dashboard?msg=google-connected")
	has("me", me(b), true, owner.ID)
	expect("one step now", signIn(newBrowser(), ""), "/dashboard")
	if _, err := app.Accounts.LogIn(ctx, owner.EmailAddress, password); err != nil {
		t.Errorf("the password stopped working: %v", err)
	}
	_, page = do(b, "GET", "/account", "")
	has("account page", page, true, "Google or your password")

	// Deleting an account that has no password.
	google.who = person
	b = newBrowser()
	signIn(b, "")
	resp, page = do(b, "POST", "/account/delete", `{"emailAddress":"someone@example.com"}`)
	expect("wrong address", resp.StatusCode, 401)
	has("wrong address", page, true, "the email address of this account")
	has("wrong address keeps the right form", page, true, `name="emailAddress"`)
	resp, _ = do(b, "POST", "/account/delete", `{"password":""}`)
	expect("nothing entered", resp.StatusCode, 401)
	resp, _ = do(b, "POST", "/account/delete", `{"emailAddress":" `+strings.ToUpper(person.EmailAddress)+`"}`)
	expect("deleted", resp.Header.Get("HX-Redirect"), "/?msg=account-deleted")
	expect("starts afresh", signIn(newBrowser(), ""), "/auth/google/finish")

	for _, secret := range []string{state, "code=good"} {
		if strings.Contains(logs.String(), secret) {
			t.Errorf("the request log has %q", secret)
		}
	}
}

package server

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	accounts "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/accounts/domain"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

// outbox is a Mailer that hands the emails to the test.
type outbox chan [3]string

func (o outbox) Send(_ context.Context, to, subject, text string) error {
	o <- [3]string{to, subject, text}
	return nil
}

func TestPasswordReset(t *testing.T) {
	app, db := openApp(t)
	var requests bytes.Buffer
	app.InfoLogger.SetOutput(&requests)
	app.ErroMessage.SetOutput(io.Discard)
	router := app.Routes()
	ctx := context.Background()

	call := func(method, path, body, token string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Host = "evil.example"
		req.Header.Set("Accept", "text/html")
		if token != "" {
			req.AddCookie(&http.Cookie{Name: "access", Value: token})
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}
	expect := func(what string, got, want any) {
		t.Helper()
		if got != want {
			t.Errorf("%s = %v, want %v", what, got, want)
		}
	}

	// Without an email service the feature is off.
	app.Accounts.Mail = nil
	expect("forgot page without email", call("GET", "/forgot-password", "", "").Code, 404)
	expect("login page links to it", strings.Contains(call("GET", "/login", "", "").Body.String(), "/forgot-password"), false)

	mail := make(outbox, 10)
	app.Accounts.Mail, app.Accounts.SiteURL = mail, "https://tickets.example/"
	expect("login page links to it now", strings.Contains(call("GET", "/login", "", "").Body.String(), "/forgot-password"), true)
	expect("forgot page", call("GET", "/forgot-password", "", "").Code, 200)

	id := uuid.NewString()
	u, err := app.Accounts.SignUp(ctx, accounts.SignUp{UserName: "p-" + id[:12], EmailAddress: id + "@example.com", Password: "plum-kettle-42"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Exec("DELETE FROM users WHERE id = $1", u.ID) })
	login, err := app.Accounts.LogIn(ctx, u.EmailAddress, "plum-kettle-42")
	if err != nil {
		t.Fatal(err)
	}

	ask := func(email string) *httptest.ResponseRecorder {
		return call("POST", "/forgot-password", `{"emailAddress":"`+email+`"}`, "")
	}
	link := regexp.MustCompile(`https?://\S+`)
	received := func() string {
		t.Helper()
		select {
		case m := <-mail:
			expect("sent to", m[0], u.EmailAddress)
			return link.FindString(m[2])
		case <-time.After(5 * time.Second):
			t.Fatal("no email arrived")
			return ""
		}
	}

	// Known and unknown addresses get the same answer.
	known, unknown := ask(strings.ToUpper(u.EmailAddress)), ask("nobody-"+u.EmailAddress)
	expect("unknown address", unknown.Code, known.Code)
	same := func(r *httptest.ResponseRecorder, email string) string {
		return strings.ReplaceAll(r.Body.String(), email, "X")
	}
	expect("answers match", same(known, strings.ToUpper(u.EmailAddress)), same(unknown, "nobody-"+u.EmailAddress))
	first := received()
	if !strings.HasPrefix(first, "https://tickets.example/reset-password?token=") {
		t.Fatalf("link = %s", first)
	}
	ask(u.EmailAddress)
	second := received()
	ask(u.EmailAddress)
	received()
	expect("fourth request looks the same", ask(u.EmailAddress).Code, 200)
	select {
	case m := <-mail:
		t.Errorf("an email too many: %v", m)
	case <-time.After(200 * time.Millisecond):
	}

	path := strings.TrimPrefix(first, "https://tickets.example")
	token := func(l string) string {
		parsed, _ := url.Parse(l)
		return parsed.Query().Get("token")
	}
	page := call("GET", path, "", "")
	if page.Code != 200 || page.Header().Get("Referrer-Policy") != "no-referrer" || page.Header().Get("Cache-Control") != "no-store" || !strings.Contains(page.Body.String(), token(first)) {
		t.Errorf("reset page = %d %v", page.Code, page.Header())
	}
	expect("the token is in the logs", strings.Contains(requests.String(), token(first)), false)

	expired, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"userID": u.ID, "exp": time.Now().Add(-time.Minute).Unix()}).SignedString([]byte(testSecret))
	for name, bad := range map[string]string{"empty": "", "garbage": "x.y.z", "a login token": login, "badly signed": expired, "tampered": token(first) + "x"} {
		expect("page with "+name, call("GET", "/reset-password?token="+url.QueryEscape(bad), "", "").Code, 422)
		expect("reset with "+name, call("POST", "/reset-password", `{"token":"`+bad+`","password":"amber-ladder-7"}`, "").Code, 422)
	}
	reset := func(l, password string) *httptest.ResponseRecorder {
		return call("POST", "/reset-password", `{"token":"`+token(l)+`","password":"`+password+`"}`, "")
	}
	if short := reset(first, "short"); short.Code != 422 || !strings.Contains(short.Body.String(), "t least 10 characters") || !strings.Contains(short.Body.String(), token(first)) {
		t.Errorf("short password = %d %s", short.Code, short.Body)
	}
	expect("login before the reset", call("GET", "/my/tickets", "", login).Code, 200)

	done := reset(first, "amber-ladder-7")
	expect("reset", done.Code, 200)
	expect("goes to", done.Header().Get("HX-Redirect"), "/login?msg=password-reset")
	expect("message", strings.Contains(call("GET", "/login?msg=password-reset", "", "").Body.String(), "Your password has been changed."), true)
	expect("the same link again", reset(first, "password3").Code, 422)
	expect("an older unused link", reset(second, "password3").Code, 422)
	expect("old login", call("GET", "/my/tickets", "", login).Code, http.StatusSeeOther)
	if _, err := app.Accounts.LogIn(ctx, u.EmailAddress, "plum-kettle-42"); !errors.Is(err, accounts.ErrBadCredentials) {
		t.Errorf("old password: %v", err)
	}
	if _, err := app.Accounts.LogIn(ctx, u.EmailAddress, "amber-ladder-7"); err != nil {
		t.Errorf("new password: %v", err)
	}
}

package server

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	accounts "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/accounts/domain"
	ticketing "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/ticketing/domain"
	"github.com/google/uuid"
)

// TestFriends goes through the site as people who know each other, and as one
// who doesn't: adding, seeing who is going, inviting, and what stays hidden.
func TestFriends(t *testing.T) {
	app, db := openApp(t)
	var logs strings.Builder
	app.InfoLogger.SetOutput(&logs)
	app.ErroMessage.SetOutput(io.Discard)
	router := app.Routes()
	ctx := context.Background()
	const password = "plum-kettle-42"

	newUser := func(prefix string) *accounts.User {
		id := uuid.NewString()
		u, err := app.Accounts.SignUp(ctx, accounts.SignUp{UserName: prefix + "-" + id[:8], EmailAddress: id + "@example.com", Password: password})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Exec("DELETE FROM users WHERE id = $1", u.ID) })
		return u
	}
	newEvent := func(owner *accounts.User, visibility string) *ticketing.Event {
		e := &ticketing.Event{EventName: "Party " + uuid.NewString()[:8], Location: "Lagos", StartTime: time.Now().Add(48 * time.Hour),
			TotalCapacity: 10, AvailableTickets: 10, Category: "Music", TicketsTypes: "GA", OrganizerId: &owner.ID, Visibility: visibility}
		if err := app.Ticketing.Events.Add(ctx, e); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Exec("DELETE FROM events WHERE id = $1", e.Id) })
		return e
	}
	call := func(u *accounts.User, method, path string, form url.Values) (int, string) {
		req := httptest.NewRequest(method, path, strings.NewReader(form.Encode()))
		req.Header.Set("Accept", "text/html")
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if u != nil {
			token, err := app.Accounts.Tokens.Issue(u)
			if err != nil {
				t.Fatal(err)
			}
			req.AddCookie(&http.Cookie{Name: "access", Value: token})
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec.Code, rec.Body.String()
	}
	get := func(u *accounts.User, path string) string {
		t.Helper()
		code, body := call(u, "GET", path, nil)
		if code != http.StatusOK {
			t.Fatalf("GET %s = %d\n%.300s", path, code, body)
		}
		return body
	}
	post := func(u *accounts.User, path string, want int, form ...string) string {
		t.Helper()
		values := url.Values{}
		for i := 0; i < len(form); i += 2 {
			values.Set(form[i], form[i+1])
		}
		code, body := call(u, "POST", path, values)
		if code != want {
			t.Errorf("POST %s %v = %d, want %d\n%.300s", path, form, code, want, body)
		}
		return body
	}
	has := func(what, body string, want bool, parts ...string) {
		t.Helper()
		for _, part := range parts {
			if strings.Contains(body, part) != want {
				t.Errorf("%s: contains %q = %v, want %v", what, part, !want, want)
			}
		}
	}

	ada, bola, stranger := newUser("ada"), newUser("bola"), newUser("eve")
	party, secret := newEvent(stranger, ""), newEvent(ada, ticketing.Private)
	partyPage, secretPage := "/event/"+party.Id, "/event/"+secret.Id
	secretLink := secretPage + "?invite=" + secret.InviteToken

	// Logged out, there is nothing to see but the way in.
	if code, _ := call(nil, "GET", "/friends", nil); code != http.StatusSeeOther {
		t.Errorf("friends page logged out = %d", code)
	}
	post(nil, "/friends/add", http.StatusUnauthorized, "username", bola.UserName)
	has("public event for a guest", get(nil, partyPage), true, "Go with friends", "/login?next=", "wa.me", "Copy link")

	// Adding.
	has("someone else's add link", get(ada, "/friends?add="+bola.UserName), true, `value="`+bola.UserName+`"`)
	has("unknown name", post(ada, "/friends/add", 422, "username", "nobody-here"), true, "Nobody has that username", `value="nobody-here"`)
	has("yourself", post(ada, "/friends/add", 422, "username", ada.UserName), true, "your own username")
	has("add", post(ada, "/friends/add", 200, "username", bola.UserName), true, "Request sent", "Waiting for "+bola.UserName)
	has("add twice", post(ada, "/friends/add", 422, "username", bola.UserName), true, "already asked")

	page := get(bola, "/friends")
	has("bola's requests", page, true, "Friend requests", "Accept "+ada.UserName, `class="badge">1<`)
	has("bola's requests", page, false, ada.EmailAddress)

	// Before accepting, neither sees the other's plans.
	post(ada, partyPage+"/book", 200, "quantity", "1")
	has("before accepting", get(bola, partyPage), false, ada.UserName)
	has("accept", post(bola, "/friends/accept", 200, "id", ada.ID), true, "Your friends", ada.UserName, party.EventName)
	has("the number goes away", get(bola, "/friends"), false, `class="badge"`)

	// After, bola sees ada going: on the event, in the lists and on Friends.
	const adaGoing = " is going"
	has("event page", get(bola, partyPage), true, ada.UserName+adaGoing, `class="tag good">Going`)
	has("browse", get(bola, "/events-partial?eventName="+url.QueryEscape(party.EventName)), true, ada.UserName+adaGoing)
	has("event page for a stranger", get(stranger, partyPage), false, ada.UserName, bola.UserName)
	has("event page for a guest", get(nil, partyPage), false, ada.UserName, bola.UserName)

	// Hiding plans.
	has("hide", post(ada, "/friends/sharing", 200), true, "can&#39;t see where you")
	has("hidden", get(bola, partyPage), false, ada.UserName+adaGoing)
	has("hidden on Friends", get(bola, "/friends"), false, party.EventName)
	has("show", post(ada, "/friends/sharing", 200, "share", "yes"), true, " checked")
	has("shown", get(bola, partyPage), true, ada.UserName+adaGoing)

	// Inviting to a private event sends its link, to friends only.
	has("private event for its organizer", get(ada, secretPage), true, "Invite "+bola.UserName, secret.InviteToken, "Replace this link")
	post(ada, secretPage+"/invite", 404, "id", stranger.ID)
	post(ada, secretPage+"/invite", 404, "id", "not-an-id")
	post(stranger, secretPage+"/invite", 404, "id", ada.ID)
	has("invite", post(ada, secretPage+"/invite", 200, "id", bola.ID), true, "Invited")
	has("invited already", get(ada, secretPage), true, "✓ Invited")
	page = get(bola, "/friends")
	has("bola's invitation", page, true, "You're invited", ada.UserName+" invited you", secretLink, `class="badge">1<`)
	has("guest with the link", get(bola, secretLink), true, secret.EventName, "Invite "+ada.UserName)

	// Once booked without the link in hand, they can't pass it on.
	post(bola, secretPage+"/book?invite="+secret.InviteToken, 200, "quantity", "1")
	has("ticket holder without the link", get(bola, secretPage), false, "wa.me", "Invite "+ada.UserName, secret.InviteToken)
	post(bola, secretPage+"/invite", 404, "id", ada.ID)
	has("ada sees bola on the private event", get(ada, secretPage), true, bola.UserName+adaGoing)
	has("but not on the Friends page", get(ada, "/friends"), false, secret.EventName)
	has("invitation is answered", get(bola, "/friends"), false, "You're invited")

	// Dismissing, and removing.
	open := newEvent(ada, "")
	post(ada, "/event/"+open.Id+"/invite", 200, "id", bola.ID)
	has("invited to a public event", get(bola, "/friends"), true, open.EventName)
	has("dismiss", post(bola, "/friends/dismiss", 200, "id", open.Id), false, open.EventName)
	if _, err := db.Exec("UPDATE events SET start_time = now() - interval '1 minute' WHERE id = $1", open.Id); err != nil {
		t.Fatal(err)
	}
	has("started", post(ada, "/event/"+open.Id+"/invite", 422, "id", bola.ID), true, "already started")
	has("started page", get(ada, "/event/"+open.Id), false, "wa.me")

	has("remove", post(bola, "/friends/remove", 200, "id", ada.ID), false, ada.UserName)
	post(bola, "/friends/remove", 200, "id", ada.ID) // a second click is harmless
	has("after removing", get(bola, partyPage), false, ada.UserName)
	has("after removing, the other way", get(ada, secretPage), false, bola.UserName)

	// Deleting an account takes its friendships and invitations with it.
	post(ada, "/friends/add", 200, "username", bola.UserName)
	post(bola, "/friends/accept", 200, "id", ada.ID)
	post(ada, partyPage+"/invite", 200, "id", bola.ID)
	if err := app.Accounts.Delete(ctx, ada.ID, password); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := db.QueryRow(`SELECT (SELECT count(*) FROM friendships WHERE $1 IN (requester, addressee))
		+ (SELECT count(*) FROM event_invites WHERE $1 IN (sender, recipient))`, ada.ID).Scan(&left); err != nil || left != 0 {
		t.Errorf("rows left after deleting the account = %d, %v", left, err)
	}
	has("bola's page afterwards", get(bola, "/friends"), false, ada.UserName)

	if strings.Contains(logs.String(), secret.InviteToken) {
		t.Error("the invite token was written to the request log")
	}
}

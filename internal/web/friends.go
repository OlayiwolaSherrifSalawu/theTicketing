package web

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	accounts "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/accounts/domain"
	friends "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/friends/domain"
	ticketing "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/ticketing/domain"
	"github.com/google/uuid"
)

// The Friends page, and the friends part of an event's page.

const friendsBodyLimit = 4 << 10

type friendsPanel struct {
	friends.Circle
	Invites     []friends.Invite
	Outings     []friends.Outing
	SharesPlans bool
	Typed       string // the username in the box
	Note, Error string
	AddURL      string // opens this page with the member's own name filled in
	WhatsAppURL string
}

func (a *Application) FriendsPageHandler(w http.ResponseWriter, r *http.Request) {
	data := a.pageData(r, "friends")
	panel, err := a.friendsPanel(r)
	if err != nil {
		a.serverError(w, err)
		return
	}
	if name := r.URL.Query().Get("add"); name != data["User"].(*accounts.User).UserName {
		panel.Typed = name
	}
	data["Panel"] = panel
	a.render(w, http.StatusOK, "friends.tmpl", data)
}

func (a *Application) friendsPanel(r *http.Request) (friendsPanel, error) {
	ctx, user := r.Context(), a.currentUser(r)
	var p friendsPanel
	var err1, err2, err3, err4 error
	p.Circle, err1 = a.Friends.Circle(ctx, user.ID)
	p.Invites, err2 = a.Friends.Invites(ctx, user.ID)
	p.Outings, err3 = a.Friends.Outings(ctx, user.ID)
	p.SharesPlans, err4 = a.Friends.SharesPlans(ctx, user.ID)
	p.AddURL = a.origin(r) + "/friends?" + url.Values{"add": {user.UserName}}.Encode()
	p.WhatsAppURL = whatsAppURL("Add me on theTicketing and we can see what we're both going to: " + p.AddURL)
	return p, errors.Join(err1, err2, err3, err4)
}

// showFriends answers a form on the Friends page with the page's new state.
func (a *Application) showFriends(w http.ResponseWriter, r *http.Request, status int, typed, note, problem string) {
	panel, err := a.friendsPanel(r)
	if err != nil {
		a.serverError(w, err)
		return
	}
	panel.Typed, panel.Note, panel.Error = typed, note, problem
	if err := a.Templates.RenderPartial(w, status, "friends.tmpl", "friends_panel", panel); err != nil {
		a.serverError(w, err)
	}
}

func (a *Application) AddFriendHandler(w http.ResponseWriter, r *http.Request) {
	userID, _ := extractUserFromContext(r.Context())
	r.Body = http.MaxBytesReader(w, r.Body, friendsBodyLimit)
	typed := r.PostFormValue("username")
	person, already, err := a.Friends.Add(r.Context(), userID, typed)
	problem := ""
	switch {
	case err == nil && already:
		a.showFriends(w, r, http.StatusOK, "", "You and "+person.UserName+" are now friends.", "")
		return
	case err == nil:
		a.showFriends(w, r, http.StatusOK, "", "Request sent. You'll be friends once "+person.UserName+" accepts.", "")
		return
	case errors.Is(err, friends.ErrNoSuchPerson):
		problem = "Nobody has that username. Check the spelling, or send them your link."
	case errors.Is(err, friends.ErrSelf):
		problem = "That's your own username."
	case errors.Is(err, friends.ErrAlreadyFriends):
		problem = "You and " + person.UserName + " are already friends."
	case errors.Is(err, friends.ErrAlreadyAsked):
		problem = "You've already asked " + person.UserName + ", who hasn't accepted yet."
	case errors.Is(err, friends.ErrTooManyWaiting):
		problem = fmt.Sprintf("You have %d requests waiting for an answer, which is the most you can have.", friends.MaxWaiting)
	default:
		a.serverError(w, err)
		return
	}
	a.showFriends(w, r, http.StatusUnprocessableEntity, typed, "", problem)
}

// personAction runs do for the member named by the form's id. Someone who is
// no longer there to act on is not an error: the page just shows that.
func (a *Application) personAction(do func(r *http.Request, userID, otherID string) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, _ := extractUserFromContext(r.Context())
		id, ok := a.formID(w, r)
		if !ok {
			return
		}
		if err := do(r, userID, id); err != nil && !errors.Is(err, friends.ErrNotFriends) {
			a.serverError(w, err)
			return
		}
		a.showFriends(w, r, http.StatusOK, "", "", "")
	}
}

func (a *Application) AcceptFriendHandler() http.HandlerFunc {
	return a.personAction(func(r *http.Request, userID, otherID string) error {
		return a.Friends.Answer(r.Context(), userID, otherID, true)
	})
}

func (a *Application) DeclineFriendHandler() http.HandlerFunc {
	return a.personAction(func(r *http.Request, userID, otherID string) error {
		return a.Friends.Answer(r.Context(), userID, otherID, false)
	})
}

func (a *Application) RemoveFriendHandler() http.HandlerFunc {
	return a.personAction(func(r *http.Request, userID, otherID string) error {
		return a.Friends.Remove(r.Context(), userID, otherID)
	})
}

// DismissInviteHandler hides the invitations to the event in the form's id.
func (a *Application) DismissInviteHandler() http.HandlerFunc {
	return a.personAction(func(r *http.Request, userID, eventID string) error {
		return a.Friends.DismissInvite(r.Context(), userID, eventID)
	})
}

func (a *Application) SharePlansHandler(w http.ResponseWriter, r *http.Request) {
	userID, _ := extractUserFromContext(r.Context())
	r.Body = http.MaxBytesReader(w, r.Body, friendsBodyLimit)
	share := r.PostFormValue("share") != ""
	if err := a.Friends.SetSharesPlans(r.Context(), userID, share); err != nil {
		a.serverError(w, err)
		return
	}
	note := "Saved. Friends can't see where you're going."
	if share {
		note = "Saved. Friends can see where you're going."
	}
	a.showFriends(w, r, http.StatusOK, "", note, "")
}

// formID reads the form's id, answering 404 itself if it isn't one.
func (a *Application) formID(w http.ResponseWriter, r *http.Request) (string, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, friendsBodyLimit)
	id, err := uuid.Parse(r.PostFormValue("id"))
	if err != nil {
		a.notFound(w, r)
		return "", false
	}
	return id.String(), true
}

// ---- On an event's page ----

type eventFriends struct {
	EventID     string
	Invite      string // "?invite=..." for visitors using an invite link
	LoggedIn    bool
	Going       string // "ada and bola are going"
	MayShare    bool   // the event can still be passed on, and by this visitor
	Rows        []inviteRow
	ShareURL    string
	WhatsAppURL string
}

type inviteRow struct {
	friends.Person
	EventID, Invite string
	Going, Invited  bool
	Error           string
}

// eventFriends is who the visitor knows that is going, and whom they can
// invite. Only people who can open the event by themselves may pass a private
// one on, which leaves out ticket holders without the link.
func (a *Application) eventFriends(r *http.Request, e *ticketing.Event, user *accounts.User) (eventFriends, error) {
	f := eventFriends{EventID: e.Id, Invite: inviteQuery(r, e), LoggedIn: user != nil}
	userID := ""
	if user != nil {
		userID = user.ID
	}
	f.MayShare = !e.Sample && !e.Started(time.Now()) && e.OpenTo(viewer(r, userID))
	if f.MayShare {
		f.ShareURL = a.shareURL(r, e)
		f.WhatsAppURL = whatsAppURL("Come to " + e.EventName + " with me: " + f.ShareURL)
	}
	if user == nil {
		return f, nil
	}
	ctx := r.Context()
	going, err := a.Friends.Going(ctx, userID, []string{e.Id})
	if err != nil {
		return f, err
	}
	f.Going = goingText(going[e.Id])
	if !f.MayShare {
		return f, nil
	}
	circle, err := a.Friends.Circle(ctx, userID)
	if err != nil {
		return f, err
	}
	invited, err := a.Friends.Invited(ctx, userID, e.Id)
	if err != nil {
		return f, err
	}
	isGoing := map[string]bool{}
	for _, p := range going[e.Id] {
		isGoing[p.ID] = true
	}
	for _, p := range circle.Friends {
		f.Rows = append(f.Rows, inviteRow{Person: p, EventID: e.Id, Invite: f.Invite, Going: isGoing[p.ID], Invited: invited[p.ID]})
	}
	return f, nil
}

// InviteFriendHandler invites one friend, and answers with their row.
func (a *Application) InviteFriendHandler(w http.ResponseWriter, r *http.Request) {
	userID, _ := extractUserFromContext(r.Context())
	event, ok := a.pageEvent(w, r)
	if !ok {
		return
	}
	friendID, ok := a.formID(w, r)
	if !ok {
		return
	}
	if !event.OpenTo(viewer(r, userID)) {
		a.notFound(w, r)
		return
	}
	circle, err := a.Friends.Circle(r.Context(), userID)
	if err != nil {
		a.serverError(w, err)
		return
	}
	row := inviteRow{EventID: event.Id, Invite: inviteQuery(r, event)}
	for _, p := range circle.Friends {
		if p.ID == friendID {
			row.Person = p
		}
	}
	if row.ID == "" {
		a.notFound(w, r)
		return
	}
	status, token := http.StatusOK, ""
	if event.IsPrivate() {
		token = event.InviteToken
	}
	if event.Sample {
		status, row.Error = http.StatusUnprocessableEntity, "This is a sample event."
	} else if event.Started(time.Now()) {
		status, row.Error = http.StatusUnprocessableEntity, "This event has already started."
	} else if err := a.Friends.Invite(r.Context(), userID, friendID, event.Id, token); err != nil && !errors.Is(err, friends.ErrNotFriends) {
		a.serverError(w, err)
		return
	} else {
		row.Invited = err == nil
	}
	if err := a.Templates.RenderPartial(w, status, "event.tmpl", "invite_row", row); err != nil {
		a.serverError(w, err)
	}
}

// addFriends notes on each card which of the visitor's friends are going. The
// list is still useful without that, so a failure is only logged.
func (a *Application) addFriends(r *http.Request, cards []EventCard) {
	userID := a.currentUserID(r)
	if userID == "" || len(cards) == 0 {
		return
	}
	ids := make([]string, len(cards))
	for i, c := range cards {
		ids[i] = c.ID
	}
	going, err := a.Friends.Going(r.Context(), userID, ids)
	if err != nil {
		a.logError(err)
		return
	}
	for i := range cards {
		cards[i].Friends = goingText(going[cards[i].ID])
	}
}

// goingText names up to two people, and counts the rest.
func goingText(people []friends.Person) string {
	switch n := len(people); n {
	case 0:
		return ""
	case 1:
		return people[0].UserName + " is going"
	case 2:
		return people[0].UserName + " and " + people[1].UserName + " are going"
	default:
		return fmt.Sprintf("%s, %s and %d more are going", people[0].UserName, people[1].UserName, n-2)
	}
}

// whatsAppURL opens WhatsApp with the text ready to send to whoever they pick.
func whatsAppURL(text string) string {
	return "https://wa.me/?text=" + strings.ReplaceAll(url.QueryEscape(text), "+", "%20")
}

package postgres_test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	accounts "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/accounts/domain"
	accountsdb "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/accounts/postgres"
	"github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/database"
	"github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/friends/app"
	friends "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/friends/domain"
	"github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/friends/postgres"
	ticketing "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/ticketing/domain"
	ticketingdb "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/ticketing/postgres"
	"github.com/google/uuid"
)

type fixture struct {
	*testing.T
	db       *sql.DB
	friends  *app.Service
	events   ticketing.Events
	bookings ticketing.Bookings
}

// open connects to TEST_DATABASE_URL and migrates it, or skips.
func open(t *testing.T) fixture {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	db, err := sql.Open("postgres", url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := database.Migrate(db, "../../../database"); err != nil {
		t.Fatal(err)
	}
	return fixture{t, db, &app.Service{Store: &postgres.Store{DB: db}}, &ticketingdb.Events{DB: db}, &ticketingdb.Bookings{DB: db}}
}

func (f fixture) must(err error) {
	f.Helper()
	if err != nil {
		f.Fatal(err)
	}
}

// user adds a member whose name starts with prefix.
func (f fixture) user(prefix string) friends.Person {
	f.Helper()
	id := uuid.NewString()
	u := &accounts.User{ID: id, UserName: prefix + "-" + id[:8], EmailAddress: id + "@example.com", CreatedAt: time.Now(), PasswordHash: accounts.LockedPassword}
	f.must((&accountsdb.Users{DB: f.db}).Add(f.Context(), u))
	f.Cleanup(func() { f.db.Exec("DELETE FROM users WHERE id = $1", id) })
	return friends.Person{ID: id, UserName: u.UserName}
}

func (f fixture) event(owner friends.Person, visibility string) *ticketing.Event {
	f.Helper()
	e := &ticketing.Event{EventName: "F " + uuid.NewString()[:8], Location: "Lagos", StartTime: time.Now().Add(48 * time.Hour),
		TotalCapacity: 50, AvailableTickets: 50, TicketsTypes: "GA", Category: "Music", OrganizerId: &owner.ID, Visibility: visibility}
	f.must(f.events.Add(f.Context(), e))
	f.Cleanup(func() { f.db.Exec("DELETE FROM events WHERE id = $1", e.Id) })
	return e
}

func (f fixture) book(e *ticketing.Event, who friends.Person) string {
	f.Helper()
	ticket, err := f.bookings.Book(f.Context(), e.Id, who.ID, 1)
	f.must(err)
	return ticket.Id
}

func (f fixture) befriend(a, b friends.Person) {
	f.Helper()
	_, err := f.friends.Ask(f.Context(), a.ID, b.ID)
	f.must(err)
	f.must(f.friends.Answer(f.Context(), b.ID, a.ID, true))
}

// circle describes who a member is connected to, such as "friends:ada-1f".
func (f fixture) circle(who friends.Person) string {
	f.Helper()
	c, err := f.friends.Circle(f.Context(), who.ID)
	f.must(err)
	var parts []string
	for _, group := range []struct {
		name   string
		people []friends.Person
	}{{"friends", c.Friends}, {"asking", c.Asking}, {"asked", c.Asked}} {
		for _, p := range group.people {
			parts = append(parts, group.name+":"+p.UserName)
		}
	}
	return strings.Join(parts, " ")
}

func (f fixture) expect(what string, got, want any) {
	f.Helper()
	if got != want {
		f.Errorf("%s = %v, want %v", what, got, want)
	}
}

func TestAsking(t *testing.T) {
	f := open(t)
	ctx := t.Context()
	ada, bola, chidi := f.user("Ada"), f.user("bola"), f.user("chidi")

	add := func(who friends.Person, name string) (bool, error) {
		_, now, err := f.friends.Add(ctx, who.ID, name)
		return now, err
	}
	refuse := func(what string, err, want error) {
		t.Helper()
		if !errors.Is(err, want) {
			t.Errorf("%s: %v, want %v", what, err, want)
		}
	}
	_, err := add(ada, "nobody-"+uuid.NewString()[:8])
	refuse("a stranger's name", err, friends.ErrNoSuchPerson)
	_, err = add(ada, ada.UserName)
	refuse("yourself", err, friends.ErrSelf)

	// Spaces, an @ and capitals don't matter.
	now, err := add(bola, " @"+strings.ToUpper(ada.UserName)+" ")
	f.must(err)
	f.expect("friends straight away", now, false)
	f.expect("ada", f.circle(ada), "asking:"+bola.UserName)
	f.expect("bola", f.circle(bola), "asked:"+ada.UserName)
	_, err = add(bola, ada.UserName)
	refuse("asking twice", err, friends.ErrAlreadyAsked)

	// Only the person asked can answer.
	refuse("accepting your own request", f.friends.Answer(ctx, bola.ID, ada.ID, true), friends.ErrNotFriends)
	refuse("answering for someone else", f.friends.Answer(ctx, chidi.ID, bola.ID, true), friends.ErrNotFriends)
	refuse("removing before they accept", f.friends.Remove(ctx, bola.ID, ada.ID), friends.ErrNotFriends)

	// Declining is quiet: it looks like waiting, and asking again is refused.
	f.must(f.friends.Answer(ctx, ada.ID, bola.ID, false))
	f.expect("ada after declining", f.circle(ada), "")
	f.expect("bola after being declined", f.circle(bola), "asked:"+ada.UserName)
	_, err = add(bola, ada.UserName)
	refuse("asking again after a no", err, friends.ErrAlreadyAsked)
	refuse("accepting after declining", f.friends.Answer(ctx, ada.ID, bola.ID, true), friends.ErrNotFriends)

	// Whoever declined can still change their mind by asking.
	now, err = add(ada, bola.UserName)
	f.must(err)
	f.expect("friends after both asked", now, true)
	f.expect("ada", f.circle(ada), "friends:"+bola.UserName)
	f.expect("bola", f.circle(bola), "friends:"+ada.UserName)
	_, err = add(bola, ada.UserName)
	refuse("asking a friend", err, friends.ErrAlreadyFriends)

	f.must(f.friends.Remove(ctx, bola.ID, ada.ID))
	f.expect("ada after removal", f.circle(ada), "")
	refuse("removing twice", f.friends.Remove(ctx, bola.ID, ada.ID), friends.ErrNotFriends)
	_, err = add(bola, ada.UserName)
	f.must(err) // they can ask again
}

func TestNamesThatDifferByCase(t *testing.T) {
	f := open(t)
	lower, upper := f.user("sam"), f.user("x")
	upper.UserName = strings.ToUpper(lower.UserName)
	if _, err := f.db.Exec("UPDATE users SET username = $2 WHERE id = $1", upper.ID, upper.UserName); err != nil {
		t.Skip("usernames already ignore case: ", err)
	}
	for _, want := range []friends.Person{lower, upper} {
		got, err := f.friends.ByUserName(t.Context(), want.UserName)
		f.must(err)
		f.expect("exact name", got, want)
	}
	mixed := "Sam" + lower.UserName[3:]
	if got, err := f.friends.ByUserName(t.Context(), mixed); !errors.Is(err, friends.ErrNoSuchPerson) {
		t.Errorf("a name that fits two people found %v, %v", got, err)
	}
}

func TestTooManyWaiting(t *testing.T) {
	f := open(t)
	ada, late, asker := f.user("ada"), f.user("late"), f.user("asker")
	for range friends.MaxWaiting {
		_, err := f.friends.Ask(t.Context(), ada.ID, f.user("w").ID)
		f.must(err)
	}
	if _, _, err := f.friends.Add(t.Context(), ada.ID, late.UserName); !errors.Is(err, friends.ErrTooManyWaiting) {
		t.Errorf("one more request: %v", err)
	}
	_, err := f.friends.Ask(t.Context(), asker.ID, ada.ID)
	f.must(err)
	if _, now, err := f.friends.Add(t.Context(), ada.ID, asker.UserName); err != nil || !now {
		t.Errorf("adding someone who asked first: %v, %v", now, err)
	}
}

// TestAskingEachOtherAtOnce must leave one friendship, however it falls out.
func TestAskingEachOtherAtOnce(t *testing.T) {
	f := open(t)
	for range 10 {
		ada, bola := f.user("ada"), f.user("bola")
		var wg sync.WaitGroup
		var now [2]bool
		var errs [2]error
		for i, pair := range [][2]string{{ada.ID, bola.ID}, {bola.ID, ada.ID}} {
			wg.Go(func() { now[i], errs[i] = f.friends.Ask(context.Background(), pair[0], pair[1]) })
		}
		wg.Wait()
		f.must(errors.Join(errs[:]...))
		f.expect("exactly one of them completes it", now[0] != now[1], true)
		f.expect("ada", f.circle(ada), "friends:"+bola.UserName)
		f.expect("bola", f.circle(bola), "friends:"+ada.UserName)
	}
}

func TestSeeingWhoIsGoing(t *testing.T) {
	f := open(t)
	ctx := t.Context()
	ada, bola, chidi, asked := f.user("ada"), f.user("bola"), f.user("chidi"), f.user("asked")
	f.befriend(ada, bola)
	f.befriend(bola, chidi)
	_, err := f.friends.Ask(ctx, ada.ID, asked.ID)
	f.must(err)

	party, secret, past := f.event(chidi, ""), f.event(chidi, ticketing.Private), f.event(chidi, "")
	for _, who := range []friends.Person{ada, bola, chidi, asked} {
		f.book(party, who)
	}
	second := f.book(party, bola) // two bookings, still one person
	f.book(secret, bola)
	f.book(past, bola)
	if _, err := f.db.Exec("UPDATE events SET start_time = now() - interval '1 hour' WHERE id = $1", past.Id); err != nil {
		t.Fatal(err)
	}

	going := func(who friends.Person, e *ticketing.Event) string {
		t.Helper()
		m, err := f.friends.Going(ctx, who.ID, []string{e.Id, uuid.NewString()})
		f.must(err)
		var names []string
		for _, p := range m[e.Id] {
			names = append(names, p.UserName)
		}
		return strings.Join(names, " ")
	}
	outings := func(who friends.Person) string {
		t.Helper()
		list, err := f.friends.Outings(ctx, who.ID)
		f.must(err)
		var out []string
		for _, o := range list {
			out = append(out, o.EventName+"="+strings.Join(o.Friends, ","))
		}
		return strings.Join(out, " ")
	}

	f.expect("ada sees friends, not friends of friends or people she asked", going(ada, party), bola.UserName)
	f.expect("bola sees both friends", going(bola, party), ada.UserName+" "+chidi.UserName)
	f.expect("a pending request shows nothing", going(asked, party), "")
	f.expect("ada's list leaves out private and past events", outings(ada), party.EventName+"="+bola.UserName)
	f.expect("a pending request lists nothing", outings(asked), "")

	f.must(f.friends.SetSharesPlans(ctx, bola.ID, false))
	shares, err := f.friends.SharesPlans(ctx, bola.ID)
	f.must(err)
	f.expect("bola shares", shares, false)
	f.expect("bola is hidden on the event", going(ada, party), "")
	f.expect("bola is hidden in the list", outings(ada), "")
	f.expect("bola still sees friends", going(bola, party), ada.UserName+" "+chidi.UserName)
	f.must(f.friends.SetSharesPlans(ctx, bola.ID, true))

	f.must(f.bookings.Cancel(ctx, second, bola.ID))
	f.expect("one of two bookings cancelled", going(ada, party), bola.UserName)
	if _, err := f.db.Exec("UPDATE tickets SET status = 'cancelled' WHERE user_id = $1", bola.ID); err != nil {
		t.Fatal(err)
	}
	f.expect("all bookings cancelled", going(ada, party)+outings(ada), "")
}

func TestInviting(t *testing.T) {
	f := open(t)
	ctx := t.Context()
	ada, bola, chidi := f.user("ada"), f.user("bola"), f.user("chidi")
	f.befriend(ada, chidi)
	f.befriend(chidi, bola)
	party, secret := f.event(ada, ""), f.event(ada, ticketing.Private)

	invites := func(who friends.Person) string {
		t.Helper()
		list, err := f.friends.Invites(ctx, who.ID)
		f.must(err)
		var out []string
		for _, i := range list {
			out = append(out, i.EventName+"="+strings.Join(i.Friends, ",")+i.Token)
		}
		slices.Sort(out)
		n, err := f.friends.Waiting(ctx, who.ID)
		f.must(err)
		f.expect("number waiting", n, len(list))
		return strings.Join(out, " ")
	}

	if err := f.friends.Invite(ctx, ada.ID, bola.ID, party.Id, ""); !errors.Is(err, friends.ErrNotFriends) {
		t.Errorf("inviting someone who isn't a friend: %v", err)
	}
	f.expect("bola", invites(bola), "")

	f.must(f.friends.Invite(ctx, ada.ID, chidi.ID, party.Id, ""))
	f.must(f.friends.Invite(ctx, ada.ID, chidi.ID, party.Id, "")) // twice is once
	f.expect("chidi", invites(chidi), party.EventName+"="+ada.UserName)
	f.must(f.friends.Invite(ctx, bola.ID, chidi.ID, party.Id, ""))
	f.expect("chidi, invited by two", invites(chidi), party.EventName+"="+ada.UserName+","+bola.UserName)
	invited, err := f.friends.Invited(ctx, ada.ID, party.Id)
	f.must(err)
	f.expect("ada has invited", len(invited) == 1 && invited[chidi.ID], true)

	// Dismissing one hides it for good.
	f.must(f.friends.DismissInvite(ctx, chidi.ID, party.Id))
	f.must(f.friends.Invite(ctx, ada.ID, chidi.ID, party.Id, ""))
	f.expect("chidi after dismissing", invites(chidi), "")

	// A private event's invitation works only with its current link.
	f.must(f.friends.Invite(ctx, ada.ID, chidi.ID, secret.Id, secret.InviteToken))
	f.expect("private", invites(chidi), secret.EventName+"="+ada.UserName+secret.InviteToken)
	if _, err := f.db.Exec("UPDATE events SET invite_token = 'replaced' WHERE id = $1", secret.Id); err != nil {
		t.Fatal(err)
	}
	f.expect("after the link is replaced", invites(chidi), "")
	f.must(f.friends.Invite(ctx, ada.ID, chidi.ID, secret.Id, "replaced"))
	f.expect("invited with the new link", invites(chidi), secret.EventName+"="+ada.UserName+"replaced")

	// Booking answers an invitation.
	f.book(secret, chidi)
	f.expect("after booking", invites(chidi), "")

	// An event made private later doesn't stay open through old invitations.
	later := f.event(ada, "")
	f.must(f.friends.Invite(ctx, ada.ID, chidi.ID, later.Id, ""))
	f.expect("public", invites(chidi), later.EventName+"="+ada.UserName)
	if _, err := f.db.Exec("UPDATE events SET visibility = 'private', invite_token = 'new' WHERE id = $1", later.Id); err != nil {
		t.Fatal(err)
	}
	f.expect("made private", invites(chidi), "")

	// Ending the friendship withdraws the invitation, and only that one.
	last := f.event(ada, "")
	f.must(f.friends.Invite(ctx, ada.ID, chidi.ID, last.Id, ""))
	f.must(f.friends.Invite(ctx, bola.ID, chidi.ID, last.Id, ""))
	f.must(f.friends.Remove(ctx, chidi.ID, ada.ID))
	f.expect("after removing ada", invites(chidi), last.EventName+"="+bola.UserName)

	if _, err := f.db.Exec("UPDATE events SET start_time = now() - interval '1 minute' WHERE id = $1", last.Id); err != nil {
		t.Fatal(err)
	}
	f.expect("once it has started", invites(chidi), "")
}

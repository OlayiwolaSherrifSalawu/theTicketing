// Package domain holds the rules about friends: who counts as one, what they
// may see of each other, and inviting them to events. It knows nothing about
// HTTP or the database.
package domain

import (
	"context"
	"errors"
	"time"
)

// MaxWaiting is how many unanswered requests one person can have out.
const MaxWaiting = 50

var (
	ErrNoSuchPerson   = errors.New("nobody has that username")
	ErrSelf           = errors.New("can't befriend yourself")
	ErrAlreadyFriends = errors.New("already friends")
	ErrAlreadyAsked   = errors.New("friend request already sent")
	ErrTooManyWaiting = errors.New("too many unanswered friend requests")
	ErrNotFriends     = errors.New("not friends")
)

// Person is what other members may know about someone: never their email.
type Person struct {
	ID       string
	UserName string
}

// Circle is everyone connected to a member, by username.
type Circle struct {
	Friends []Person
	Asking  []Person // want to be friends, and are waiting for an answer
	Asked   []Person // haven't accepted. A declined request looks the same.
}

// Outing is a public event that friends are going to.
type Outing struct {
	EventID   string
	EventName string
	Category  string
	Location  string
	StartTime time.Time
	Friends   []string // usernames
}

// Invite is an invitation to an event from one or more friends.
type Invite struct {
	Outing        // Friends are the ones who sent it
	Token  string // opens a private event; empty for a public one
}

// Store keeps friendships and invitations. What a member sees of others is
// limited to accepted friends who share their plans.
type Store interface {
	// ByUserName ignores upper and lower case when that leaves one match.
	ByUserName(ctx context.Context, name string) (Person, error)
	Circle(ctx context.Context, userID string) (Circle, error)
	// Ask sends a request, or makes the two friends (true) when the other
	// person had already asked. It returns ErrAlreadyFriends or ErrAlreadyAsked.
	Ask(ctx context.Context, from, to string) (bool, error)
	// Answer accepts or declines a request, or returns ErrNotFriends if there
	// is none.
	Answer(ctx context.Context, userID, from string, accept bool) error
	// Remove ends a friendship and withdraws the invitations between the two.
	Remove(ctx context.Context, userID, friendID string) error

	SharesPlans(ctx context.Context, userID string) (bool, error)
	SetSharesPlans(ctx context.Context, userID string, share bool) error
	// Going returns which friends hold tickets to each of the events. The
	// caller must have checked that the user may see those events.
	Going(ctx context.Context, userID string, eventIDs []string) (map[string][]Person, error)
	// Outings lists upcoming public events that friends are going to.
	Outings(ctx context.Context, userID string) ([]Outing, error)

	// Invite sends an invitation, or returns ErrNotFriends. Sending the same
	// one again changes nothing, unless a private event's link was replaced.
	Invite(ctx context.Context, from, to, eventID, token string) error
	// Invited returns the IDs of the friends a user has invited to an event.
	Invited(ctx context.Context, userID, eventID string) (map[string]bool, error)
	// Invites lists invitations to events that haven't started, that the user
	// has no ticket for and that they can still open.
	Invites(ctx context.Context, userID string) ([]Invite, error)
	DismissInvite(ctx context.Context, userID, eventID string) error
	// Waiting counts the requests and invitations a user hasn't dealt with.
	Waiting(ctx context.Context, userID string) (int, error)
}

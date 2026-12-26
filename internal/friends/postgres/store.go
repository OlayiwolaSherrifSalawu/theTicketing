// Package postgres stores friendships and invitations in PostgreSQL.
package postgres

import (
	"context"
	"database/sql"
	"errors"
	"time"

	friends "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/friends/domain"
	"github.com/lib/pq"
)

const queryTimeout = 3 * time.Second

// Store implements friends.Store.
type Store struct{ DB *sql.DB }

var _ friends.Store = (*Store)(nil)

// friendsOf is the IDs of the accepted friends of user $1.
const friendsOf = `(SELECT CASE WHEN requester = $1 THEN addressee ELSE requester END
	FROM friendships WHERE $1 IN (requester, addressee) AND status = 'accepted')`

func (s *Store) ByUserName(ctx context.Context, name string) (friends.Person, error) {
	var found []friends.Person
	err := s.each(ctx, `SELECT id, username FROM users WHERE lower(username) = lower($1)
		ORDER BY username = $1 DESC LIMIT 2`, func(scan scanner) error {
		var p friends.Person
		err := scan(&p.ID, &p.UserName)
		found = append(found, p)
		return err
	}, name)
	if err != nil {
		return friends.Person{}, err
	}
	// "ada" and "ADA" can both exist. Without an exact match, don't guess.
	if len(found) == 0 || len(found) > 1 && found[0].UserName != name {
		return friends.Person{}, friends.ErrNoSuchPerson
	}
	return found[0], nil
}

func (s *Store) Circle(ctx context.Context, userID string) (friends.Circle, error) {
	var c friends.Circle
	err := s.each(ctx, `SELECT u.id, u.username, f.status, f.requester = $1
		FROM friendships f JOIN users u ON u.id = CASE WHEN f.requester = $1 THEN f.addressee ELSE f.requester END
		WHERE $1 IN (f.requester, f.addressee)
		ORDER BY lower(u.username), u.id`, func(scan scanner) error {
		var p friends.Person
		var status string
		var mine bool
		if err := scan(&p.ID, &p.UserName, &status, &mine); err != nil {
			return err
		}
		switch {
		case status == "accepted":
			c.Friends = append(c.Friends, p)
		case mine:
			c.Asked = append(c.Asked, p)
		case status == "pending":
			c.Asking = append(c.Asking, p)
		}
		return nil
	}, userID)
	return c, err
}

func (s *Store) Ask(ctx context.Context, from, to string) (bool, error) {
	// Twice, for when both people ask at the same moment: the insert that
	// loses finds the other's request the second time round.
	for range 2 {
		if n, err := s.exec(ctx, `UPDATE friendships SET status = 'accepted'
			WHERE requester = $2 AND addressee = $1 AND status <> 'accepted'`, from, to); err != nil || n > 0 {
			return n > 0, err
		}
		if n, err := s.exec(ctx, "INSERT INTO friendships(requester, addressee) VALUES ($1, $2) ON CONFLICT DO NOTHING", from, to); err != nil || n > 0 {
			return false, err
		}
		var status string
		var mine bool
		err := s.one(ctx, `SELECT status, requester = $1 FROM friendships
			WHERE LEAST(requester, addressee) = LEAST($1::uuid, $2::uuid) AND GREATEST(requester, addressee) = GREATEST($1::uuid, $2::uuid)`,
			[]any{from, to}, &status, &mine)
		switch {
		case errors.Is(err, sql.ErrNoRows):
		case err != nil:
			return false, err
		case status == "accepted":
			return false, friends.ErrAlreadyFriends
		case mine:
			return false, friends.ErrAlreadyAsked
		}
	}
	return false, friends.ErrAlreadyAsked
}

func (s *Store) Answer(ctx context.Context, userID, from string, accept bool) error {
	status := "declined"
	if accept {
		status = "accepted"
	}
	return found(s.exec(ctx, "UPDATE friendships SET status = $3 WHERE addressee = $1 AND requester = $2 AND status = 'pending'", userID, from, status))
}

func (s *Store) Remove(ctx context.Context, userID, friendID string) error {
	return found(s.exec(ctx, `WITH gone AS (
			DELETE FROM friendships WHERE status = 'accepted'
				AND ((requester = $1 AND addressee = $2) OR (requester = $2 AND addressee = $1))
			RETURNING 1
		), withdrawn AS (
			DELETE FROM event_invites WHERE EXISTS (SELECT 1 FROM gone)
				AND ((sender = $1 AND recipient = $2) OR (sender = $2 AND recipient = $1))
		)
		SELECT 1 FROM gone`, userID, friendID))
}

func (s *Store) SharesPlans(ctx context.Context, userID string) (bool, error) {
	var share bool
	err := s.one(ctx, "SELECT shares_attendance FROM users WHERE id = $1", []any{userID}, &share)
	return share, err
}

func (s *Store) SetSharesPlans(ctx context.Context, userID string, share bool) error {
	_, err := s.exec(ctx, "UPDATE users SET shares_attendance = $2 WHERE id = $1", userID, share)
	return err
}

func (s *Store) Going(ctx context.Context, userID string, eventIDs []string) (map[string][]friends.Person, error) {
	going := map[string][]friends.Person{}
	if len(eventIDs) == 0 {
		return going, nil
	}
	err := s.each(ctx, `SELECT t.event_id, u.id, u.username
		FROM tickets t JOIN users u ON u.id = t.user_id
		WHERE t.event_id = ANY($2) AND t.status = 'confirmed' AND u.shares_attendance AND u.id IN `+friendsOf+`
		GROUP BY t.event_id, u.id, u.username
		ORDER BY lower(u.username), u.id`, func(scan scanner) error {
		var event string
		var p friends.Person
		err := scan(&event, &p.ID, &p.UserName)
		going[event] = append(going[event], p)
		return err
	}, userID, pq.Array(eventIDs))
	return going, err
}

func (s *Store) Outings(ctx context.Context, userID string) ([]friends.Outing, error) {
	var outings []friends.Outing
	err := s.each(ctx, `SELECT e.id, e.event_name, e.category, e.location, e.start_time,
			array_agg(DISTINCT u.username ORDER BY u.username)
		FROM tickets t JOIN users u ON u.id = t.user_id JOIN events e ON e.id = t.event_id
		WHERE t.status = 'confirmed' AND u.shares_attendance AND u.id IN `+friendsOf+`
			AND e.visibility = 'public' AND e.start_time > now()
		GROUP BY e.id ORDER BY e.start_time, e.id LIMIT 50`, func(scan scanner) error {
		var o friends.Outing
		err := scan(&o.EventID, &o.EventName, &o.Category, &o.Location, &o.StartTime, pq.Array(&o.Friends))
		outings = append(outings, o)
		return err
	}, userID)
	return outings, err
}

func (s *Store) Invite(ctx context.Context, from, to, eventID, token string) error {
	return found(s.exec(ctx, `INSERT INTO event_invites(event_id, sender, recipient, invite_token)
		SELECT $3, $1, $2, $4 WHERE $2::uuid IN `+friendsOf+`
		ON CONFLICT (event_id, sender, recipient) DO UPDATE SET invite_token = excluded.invite_token`, from, to, eventID, token))
}

func (s *Store) Invited(ctx context.Context, userID, eventID string) (map[string]bool, error) {
	invited := map[string]bool{}
	err := s.each(ctx, "SELECT recipient FROM event_invites WHERE sender = $1 AND event_id = $2", func(scan scanner) error {
		var id string
		err := scan(&id)
		invited[id] = true
		return err
	}, userID, eventID)
	return invited, err
}

// openInvites is the invitations user $1 can act on. A private event's must
// carry its current link: replacing the link, or making the event private
// later, withdraws the ones already sent.
const openInvites = `FROM event_invites i JOIN events e ON e.id = i.event_id JOIN users u ON u.id = i.sender
	WHERE i.recipient = $1 AND NOT i.dismissed AND e.start_time > now()
		AND (e.visibility = 'public' OR i.invite_token = e.invite_token)
		AND NOT EXISTS (SELECT 1 FROM tickets t WHERE t.event_id = e.id AND t.user_id = $1 AND t.status = 'confirmed')`

func (s *Store) Invites(ctx context.Context, userID string) ([]friends.Invite, error) {
	var invites []friends.Invite
	err := s.each(ctx, `SELECT e.id, e.event_name, e.category, e.location, e.start_time,
			array_agg(u.username ORDER BY i.sent_at), CASE WHEN e.visibility = 'public' THEN '' ELSE e.invite_token END
		`+openInvites+` GROUP BY e.id ORDER BY e.start_time, e.id LIMIT 50`, func(scan scanner) error {
		var i friends.Invite
		err := scan(&i.EventID, &i.EventName, &i.Category, &i.Location, &i.StartTime, pq.Array(&i.Friends), &i.Token)
		invites = append(invites, i)
		return err
	}, userID)
	return invites, err
}

func (s *Store) DismissInvite(ctx context.Context, userID, eventID string) error {
	_, err := s.exec(ctx, "UPDATE event_invites SET dismissed = true WHERE recipient = $1 AND event_id = $2", userID, eventID)
	return err
}

func (s *Store) Waiting(ctx context.Context, userID string) (int, error) {
	var n int
	err := s.one(ctx, `SELECT (SELECT count(*) FROM friendships WHERE addressee = $1 AND status = 'pending')
		+ (SELECT count(DISTINCT e.id) `+openInvites+`)`, []any{userID}, &n)
	return n, err
}

type scanner = func(dest ...any) error

func (s *Store) each(ctx context.Context, query string, row func(scanner) error, args ...any) error {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	rows, err := s.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := row(rows.Scan); err != nil {
			return err
		}
	}
	return rows.Err()
}

func (s *Store) one(ctx context.Context, query string, args []any, dest ...any) error {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	return s.DB.QueryRowContext(ctx, query, args...).Scan(dest...)
}

func (s *Store) exec(ctx context.Context, query string, args ...any) (int64, error) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	res, err := s.DB.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// found turns "changed no rows" into ErrNotFriends.
func found(n int64, err error) error {
	if err == nil && n == 0 {
		return friends.ErrNotFriends
	}
	return err
}

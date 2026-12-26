package postgres

import (
	"context"
	"database/sql"
	"errors"
	"time"

	ticketing "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/ticketing/domain"
)

// Bookings implements ticketing.Bookings.
type Bookings struct{ DB *sql.DB }

var _ ticketing.Bookings = (*Bookings)(nil)

// Book reserves qty seats on an event for a user.
//
// The seat count is decremented by a single conditional UPDATE
// ("... WHERE available_tickets >= qty"). Postgres row-locks the event
// for the duration of the transaction, and a concurrent booker blocks on
// that lock and then re-checks the WHERE clause against the committed
// value, so two buyers can never both take the last seat.
func (s *Bookings) Book(ctx context.Context, eventID, userID string, qty int) (*ticketing.Ticket, error) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	t := &ticketing.Ticket{
		EventId:  eventID,
		UserId:   userID,
		Quantity: qty,
		Status:   ticketing.Confirmed,
	}
	var e ticketing.Event
	err = tx.QueryRowContext(ctx, `UPDATE events SET available_tickets = available_tickets - $2
		WHERE id = $1 AND available_tickets >= $2 AND start_time > now()
		RETURNING price_cents, event_name, start_time, location, category`, eventID, qty).
		Scan(&e.PriceCents, &t.EventName, &t.StartTime, &t.Location, &t.Category)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, whyNotBookable(ctx, tx, eventID)
	}
	if err != nil {
		return nil, err
	}
	t.TotalCents = e.TotalCents(qty)
	err = tx.QueryRowContext(ctx, `INSERT INTO tickets(event_id, user_id, quantity, total_cents, status)
		VALUES($1, $2, $3, $4, $5) RETURNING id, created_at`,
		t.EventId, t.UserId, t.Quantity, t.TotalCents, t.Status).Scan(&t.Id, &t.CreatedAt)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return t, nil
}

// whyNotBookable is called after the booking UPDATE matched no row, to
// tell the caller which of its conditions failed.
func whyNotBookable(ctx context.Context, tx *sql.Tx, eventID string) error {
	var e ticketing.Event
	err := tx.QueryRowContext(ctx, "SELECT start_time FROM events WHERE id = $1", eventID).Scan(&e.StartTime)
	if err != nil {
		return translate(err)
	}
	if e.Started(time.Now()) {
		return ticketing.ErrEventStarted
	}
	return ticketing.ErrSoldOut
}

// ByUser lists a user's bookings, newest first, with the event's
// name, date, location and category attached.
func (s *Bookings) ByUser(ctx context.Context, userID string) ([]*ticketing.Ticket, error) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	rows, err := s.DB.QueryContext(ctx, `SELECT t.id, t.event_id, t.user_id, t.quantity, t.total_cents, t.status,
			t.created_at, e.event_name, e.start_time, e.location, e.category
		FROM tickets t JOIN events e ON e.id = t.event_id
		WHERE t.user_id = $1
		ORDER BY t.created_at DESC, t.id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	tickets := []*ticketing.Ticket{}
	for rows.Next() {
		t := &ticketing.Ticket{}
		if err := rows.Scan(&t.Id, &t.EventId, &t.UserId, &t.Quantity, &t.TotalCents, &t.Status,
			&t.CreatedAt, &t.EventName, &t.StartTime, &t.Location, &t.Category); err != nil {
			return nil, err
		}
		tickets = append(tickets, t)
	}
	return tickets, rows.Err()
}

// Cancel cancels one of the user's confirmed bookings and returns its
// seats to the event. Bookings for events that have already started can't
// be cancelled.
func (s *Bookings) Cancel(ctx context.Context, ticketID, userID string) error {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var eventID string
	var qty int
	err = tx.QueryRowContext(ctx, `UPDATE tickets SET status = $3
		WHERE id = $1 AND user_id = $2 AND status = $4
		RETURNING event_id, quantity`,
		ticketID, userID, ticketing.Cancelled, ticketing.Confirmed).Scan(&eventID, &qty)
	if errors.Is(err, sql.ErrNoRows) {
		return whyNotCancellable(ctx, tx, ticketID, userID)
	}
	if err != nil {
		return err
	}

	res, err := tx.ExecContext(ctx, `UPDATE events SET available_tickets = available_tickets + $2
		WHERE id = $1 AND start_time > now()`, eventID, qty)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return ticketing.ErrEventStarted
	}
	return tx.Commit()
}

func whyNotCancellable(ctx context.Context, tx *sql.Tx, ticketID, userID string) error {
	var owner, status string
	err := tx.QueryRowContext(ctx, "SELECT user_id, status FROM tickets WHERE id = $1", ticketID).Scan(&owner, &status)
	if err != nil {
		return translate(err)
	}
	if owner != userID {
		// Don't reveal that someone else's ticket exists.
		return ticketing.ErrNotFound
	}
	return ticketing.ErrAlreadyCancelled
}

// HasTicket reports whether the user holds a confirmed booking for an event.
func (s *Bookings) HasTicket(ctx context.Context, eventID, userID string) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	var ok bool
	err := s.DB.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM tickets
		WHERE event_id = $1 AND user_id = $2 AND status = $3)`, eventID, userID, ticketing.Confirmed).Scan(&ok)
	return ok, err
}

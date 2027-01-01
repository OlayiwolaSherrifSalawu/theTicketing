// Package postgres stores events and tickets in PostgreSQL.
package postgres

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"time"

	ticketing "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/ticketing/domain"
)

const queryTimeout = 3 * time.Second

// Events implements ticketing.Events.
type Events struct{ DB *sql.DB }

var _ ticketing.Events = (*Events)(nil)

// eventColumns is the single column list every event query selects, in
// the order scanEvent expects.
const eventColumns = "id, artist_id, location, start_time, available_tickets, tickets_types, event_name, total_capacity, organizer_id, description, category, price_cents, image_url, visibility, invite_token, stream_url, sample"

type rowScanner interface {
	Scan(dest ...any) error
}

func scanEvent(row rowScanner) (*ticketing.Event, error) {
	e := &ticketing.Event{}
	var artistID, organizerID sql.NullString
	err := row.Scan(&e.Id, &artistID, &e.Location, &e.StartTime, &e.AvailableTickets, &e.TicketsTypes,
		&e.EventName, &e.TotalCapacity, &organizerID, &e.Description, &e.Category, &e.PriceCents, &e.ImageURL,
		&e.Visibility, &e.InviteToken, &e.StreamURL, &e.Sample)
	if err != nil {
		return nil, err
	}
	if artistID.Valid {
		e.ArtistId = &artistID.String
	}
	if organizerID.Valid {
		e.OrganizerId = &organizerID.String
	}
	return e, nil
}

func collectEvents(rows *sql.Rows) ([]*ticketing.Event, error) {
	defer rows.Close()
	events := []*ticketing.Event{}
	for rows.Next() {
		e, err := scanEvent(rows)
		if err != nil {
			return nil, err
		}
		events = append(events, e)
	}
	return events, rows.Err()
}

// Add creates an event and fills in its generated ID and invite token.
// An empty Visibility means public.
func (s *Events) Add(ctx context.Context, e *ticketing.Event) error {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	stmt := `INSERT INTO events(location, start_time, available_tickets, tickets_types, event_name, total_capacity,
		organizer_id, description, category, price_cents, image_url, visibility, stream_url, sample)
		VALUES($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, COALESCE(NULLIF($12, ''), 'public'), $13, $14)
		RETURNING id, visibility, invite_token`
	err := s.DB.QueryRowContext(ctx, stmt, e.Location, e.StartTime, e.AvailableTickets, e.TicketsTypes, e.EventName,
		e.TotalCapacity, e.OrganizerId, e.Description, e.Category, e.PriceCents, e.ImageURL,
		e.Visibility, e.StreamURL, e.Sample).Scan(&e.Id, &e.Visibility, &e.InviteToken)
	return translate(err)
}

// List returns public events. Private ones never appear here.
func (s *Events) List(ctx context.Context, f ticketing.Filter) ([]*ticketing.Event, error) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	stmt := "SELECT " + eventColumns + " FROM events WHERE visibility = 'public'"
	args := []any{}
	add := func(clause, val string) {
		args = append(args, val)
		stmt += " AND " + clause + " $" + strconv.Itoa(len(args))
	}
	if f.Location != "" {
		add("location ILIKE", "%"+f.Location+"%")
	}
	if f.Name != "" {
		add("event_name ILIKE", "%"+f.Name+"%")
	}
	if f.Category != "" {
		add("category ILIKE", f.Category)
	}
	if f.Upcoming {
		stmt += " AND start_time > now()"
	}
	if f.Real {
		stmt += " AND NOT sample"
	}

	limit := f.Limit
	if limit <= 0 {
		limit = ticketing.DefaultPageSize
	}
	if limit > ticketing.MaxPageSize {
		limit = ticketing.MaxPageSize
	}
	offset := max(f.Offset, 0)
	args = append(args, limit, offset)
	stmt += " ORDER BY sample, start_time, id LIMIT $" + strconv.Itoa(len(args)-1) + " OFFSET $" + strconv.Itoa(len(args))

	rows, err := s.DB.QueryContext(ctx, stmt, args...)
	if err != nil {
		return nil, err
	}
	return collectEvents(rows)
}

func (s *Events) ByID(ctx context.Context, id string) (*ticketing.Event, error) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	e, err := scanEvent(s.DB.QueryRowContext(ctx, "SELECT "+eventColumns+" FROM events WHERE id = $1", id))
	if err != nil {
		return nil, translate(err)
	}
	return e, nil
}

func (s *Events) ByOrganizer(ctx context.Context, organizerID string) ([]*ticketing.Event, error) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	rows, err := s.DB.QueryContext(ctx,
		"SELECT "+eventColumns+" FROM events WHERE organizer_id = $1 ORDER BY start_time, id", organizerID)
	if err != nil {
		return nil, err
	}
	return collectEvents(rows)
}

// Update overwrites the editable fields of an event the caller owns.
// Changing TotalCapacity shifts AvailableTickets by the same amount, so
// tickets already sold stay sold; a capacity below what's been sold fails
// with ErrCapacityTooLow. AvailableTickets on the input is ignored. An
// empty Visibility keeps the current one, so a client that predates the
// field can't publish a private event by accident.
func (s *Events) Update(ctx context.Context, e *ticketing.Event, organizerID string) (*ticketing.Event, error) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	// Right-hand sides in SET see the row's old values, so the
	// available_tickets expression uses the pre-update total_capacity.
	stmt := `UPDATE events SET
			event_name = $3, location = $4, start_time = $5, tickets_types = $6, description = $7,
			category = $8, price_cents = $9, image_url = $10,
			visibility = COALESCE(NULLIF($12, ''), visibility), stream_url = $13,
			available_tickets = available_tickets + ($11 - total_capacity),
			total_capacity = $11
		WHERE id = $1 AND organizer_id = $2 AND available_tickets + ($11 - total_capacity) >= 0
		RETURNING ` + eventColumns
	updated, err := scanEvent(s.DB.QueryRowContext(ctx, stmt, e.Id, organizerID, e.EventName, e.Location, e.StartTime,
		e.TicketsTypes, e.Description, e.Category, e.PriceCents, e.ImageURL, e.TotalCapacity,
		e.Visibility, e.StreamURL))
	if err == nil {
		return updated, nil
	}
	if translate(err) != ticketing.ErrNotFound {
		return nil, err
	}
	if err := s.checkOwner(ctx, e.Id, organizerID); err != nil {
		return nil, err
	}
	return nil, ticketing.ErrCapacityTooLow
}

// ResetInvite gives an event the caller owns a new invite token, so the old
// link stops working. Existing bookings are kept.
func (s *Events) ResetInvite(ctx context.Context, id, organizerID string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	var token string
	err := s.DB.QueryRowContext(ctx, `UPDATE events SET invite_token = replace(gen_random_uuid()::text, '-', '')
		WHERE id = $1 AND organizer_id = $2 RETURNING invite_token`, id, organizerID).Scan(&token)
	return token, translate(err)
}

// Delete removes an event the caller owns. Its tickets go with it
// (ON DELETE CASCADE).
func (s *Events) Delete(ctx context.Context, id, organizerID string) error {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	res, err := s.DB.ExecContext(ctx, "DELETE FROM events WHERE id = $1 AND organizer_id = $2", id, organizerID)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return s.checkOwner(ctx, id, organizerID)
	}
	return nil
}

// checkOwner explains why an owner-scoped write matched no rows:
// ErrNotFound if the event doesn't exist, ErrForbidden if someone else
// owns it, nil if the caller does own it.
func (s *Events) checkOwner(ctx context.Context, id, organizerID string) error {
	var owner sql.NullString
	err := s.DB.QueryRowContext(ctx, "SELECT organizer_id FROM events WHERE id = $1", id).Scan(&owner)
	if err != nil {
		return translate(err)
	}
	if !owner.Valid || owner.String != organizerID {
		return ticketing.ErrForbidden
	}
	return nil
}

// translate turns "no rows" into ticketing.ErrNotFound and returns any other
// error unchanged.
func translate(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return ticketing.ErrNotFound
	}
	return err
}

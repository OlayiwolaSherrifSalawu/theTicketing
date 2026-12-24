package discover

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// maxSharedPerDay keeps one account from flooding the listings.
const maxSharedPerDay = 10

var (
	ErrAlreadyListed = errors.New("link already listed")
	ErrTooManyShared = errors.New("daily limit of shared links reached")
)

// Share lists an event a member added by hand. A link that is already listed
// is left as it is, unless that listing is over.
func (s *Store) Share(ctx context.Context, userID string, e Event) error {
	var today int
	if err := s.DB.QueryRowContext(ctx, `SELECT count(*) FROM discovered_events
		WHERE submitted_by = $1 AND submitted_at > now() - interval '1 day'`, userID).Scan(&today); err != nil {
		return err
	}
	if today >= maxSharedPerDay {
		return ErrTooManyShared
	}
	var blocked bool
	if err := s.DB.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM blocked_links WHERE url = $1)`, e.URL).Scan(&blocked); err != nil {
		return err
	}
	if blocked {
		return ErrBlocked
	}
	var url string
	err := s.DB.QueryRowContext(ctx, `
		INSERT INTO discovered_events AS d (url, source, city, title, venue, address, lat, lng,
			starts_at, ends_at, has_time, image_url, category, is_free, submitted_by, submitted_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,now())
		ON CONFLICT (url) DO UPDATE SET source = $2, city = $3, title = $4, venue = $5, address = $6,
			lat = $7, lng = $8, starts_at = $9, ends_at = $10, has_time = $11, image_url = $12,
			category = $13, is_free = $14, submitted_by = $15, submitted_at = now(), seen_at = now(), reviewed_at = NULL
		WHERE d.ends_at < now()
		RETURNING url`,
		e.URL, e.Source, e.City, e.Title, e.Venue, e.Address, e.Lat, e.Lng,
		e.StartsAt, e.EndsAt, e.HasTime, e.ImageURL, e.Category, e.IsFree, userID).Scan(&url)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrAlreadyListed
	}
	return err
}

// SharedLink is one row of a member's own list.
type SharedLink struct {
	URL, Source, Title, Address string
	StartsAt                    time.Time
	Hidden                      bool // reported, and waiting for a moderator
}

// SharedBy lists a member's links to events that haven't ended.
func (s *Store) SharedBy(ctx context.Context, userID string) ([]SharedLink, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT url, source, title, address, starts_at, `+hiddenLink+` FROM discovered_events d
		WHERE submitted_by = $1 AND ends_at > now() ORDER BY starts_at`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var links []SharedLink
	for rows.Next() {
		var l SharedLink
		if err := rows.Scan(&l.URL, &l.Source, &l.Title, &l.Address, &l.StartsAt, &l.Hidden); err != nil {
			return nil, err
		}
		links = append(links, l)
	}
	return links, rows.Err()
}

// Unshare removes a link, if this member is the one who added it.
func (s *Store) Unshare(ctx context.Context, userID, url string) (bool, error) {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM discovered_events WHERE url = $1 AND submitted_by = $2`, url, userID)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

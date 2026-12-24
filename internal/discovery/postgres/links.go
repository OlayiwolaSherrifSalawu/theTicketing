package postgres

import (
	"context"
	"database/sql"
	"errors"
	"strconv"

	"github.com/lib/pq"

	discovery "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/discovery/domain"
)

const maxModerated = 200

// Links implements discovery.Links.
type Links struct{ DB *sql.DB }

var _ discovery.Links = (*Links)(nil)

// hiddenLink is true for a row d of discovered_events that visitors must not
// see: reported by enough people and not yet reviewed, or removed.
var hiddenLink = `(EXISTS (SELECT 1 FROM blocked_links b WHERE b.url = d.url)
	OR (d.submitted_by IS NOT NULL AND d.reviewed_at IS NULL
		AND (SELECT count(*) FROM link_reports r WHERE r.url = d.url) >= ` + strconv.Itoa(discovery.HideAfter) + `))`

func (s *Links) SharedToday(ctx context.Context, userID string) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	var n int
	err := s.DB.QueryRowContext(ctx, `SELECT count(*) FROM discovered_events
		WHERE submitted_by = $1 AND submitted_at > now() - interval '1 day'`, userID).Scan(&n)
	return n, err
}

func (s *Links) Blocked(ctx context.Context, url string) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	var blocked bool
	err := s.DB.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM blocked_links WHERE url = $1)`, url).Scan(&blocked)
	return blocked, err
}

func (s *Links) Add(ctx context.Context, userID string, e discovery.Event) error {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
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
		return discovery.ErrAlreadyListed
	}
	return err
}

func (s *Links) SharedBy(ctx context.Context, userID string) ([]discovery.SharedLink, error) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	rows, err := s.DB.QueryContext(ctx, `SELECT url, source, title, address, starts_at, `+hiddenLink+` FROM discovered_events d
		WHERE submitted_by = $1 AND ends_at > now() ORDER BY starts_at`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var links []discovery.SharedLink
	for rows.Next() {
		var l discovery.SharedLink
		if err := rows.Scan(&l.URL, &l.Source, &l.Title, &l.Address, &l.StartsAt, &l.Hidden); err != nil {
			return nil, err
		}
		links = append(links, l)
	}
	return links, rows.Err()
}

func (s *Links) Delete(ctx context.Context, userID, url string) error {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	res, err := s.DB.ExecContext(ctx, `DELETE FROM discovered_events WHERE url = $1 AND submitted_by = $2`, url, userID)
	if err != nil {
		return err
	}
	return found(res)
}

func (s *Links) Visible(ctx context.Context, url string) (discovery.SharedLink, error) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	var l discovery.SharedLink
	err := s.DB.QueryRowContext(ctx, `SELECT url, source, title, address, starts_at FROM discovered_events d
		WHERE url = $1 AND submitted_by IS NOT NULL AND ends_at > now() AND NOT `+hiddenLink, url).
		Scan(&l.URL, &l.Source, &l.Title, &l.Address, &l.StartsAt)
	if errors.Is(err, sql.ErrNoRows) {
		return l, discovery.ErrNoLink
	}
	return l, err
}

func (s *Links) Report(ctx context.Context, userID, url, reason string) error {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	res, err := s.DB.ExecContext(ctx, `
		INSERT INTO link_reports (url, reporter, reason)
		SELECT url, $2::uuid, $3 FROM discovered_events WHERE url = $1 AND submitted_by IS NOT NULL
		ON CONFLICT (url, reporter) DO UPDATE SET reason = $3, reported_at = now()`, url, userID, reason)
	if err != nil {
		return err
	}
	return found(res)
}

func (s *Links) ForReview(ctx context.Context) ([]discovery.ModeratedLink, error) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	rows, err := s.DB.QueryContext(ctx, `
		SELECT d.url, d.source, d.title, d.address, d.starts_at, `+hiddenLink+`, u.username,
			count(r.reporter), COALESCE(array_agg(DISTINCT r.reason) FILTER (WHERE r.reason IS NOT NULL), '{}')
		FROM discovered_events d
		JOIN users u ON u.id = d.submitted_by
		LEFT JOIN link_reports r ON r.url = d.url
		WHERE d.ends_at > now()
		GROUP BY d.url, u.username
		ORDER BY count(r.reporter) DESC, d.submitted_at DESC LIMIT $1`, maxModerated)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var links []discovery.ModeratedLink
	for rows.Next() {
		var l discovery.ModeratedLink
		if err := rows.Scan(&l.URL, &l.Source, &l.Title, &l.Address, &l.StartsAt, &l.Hidden, &l.By, &l.Reports, pq.Array(&l.Reasons)); err != nil {
			return nil, err
		}
		links = append(links, l)
	}
	return links, rows.Err()
}

func (s *Links) Keep(ctx context.Context, url string) error {
	return s.moderate(ctx, url, `UPDATE discovered_events SET reviewed_at = now() WHERE url = $1 AND submitted_by IS NOT NULL`)
}

func (s *Links) Block(ctx context.Context, url string) error {
	return s.moderate(ctx, url,
		`DELETE FROM discovered_events WHERE url = $1 AND submitted_by IS NOT NULL`,
		`INSERT INTO blocked_links (url) VALUES ($1) ON CONFLICT DO NOTHING`)
}

// moderate runs a decision and clears the reports it answers. The first
// statement must find the link.
func (s *Links) moderate(ctx context.Context, url string, statements ...string) error {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for i, q := range append(statements, `DELETE FROM link_reports WHERE url = $1`) {
		res, err := tx.ExecContext(ctx, q, url)
		if err != nil {
			return err
		}
		if i == 0 {
			if err := found(res); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

// found is discovery.ErrNoLink when a statement matched no link.
func found(res sql.Result) error {
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return errors.Join(discovery.ErrNoLink, err)
	}
	return nil
}

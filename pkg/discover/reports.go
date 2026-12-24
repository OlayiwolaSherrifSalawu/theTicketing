package discover

import (
	"context"
	"database/sql"
	"errors"
	"strconv"

	"github.com/lib/pq"
)

// hideAfter is how many members must report a shared link before it is
// hidden until a moderator looks at it.
const hideAfter = 3

const maxModerated = 200

// hiddenLink is true for a row d of discovered_events that visitors must not
// see: reported by enough people and not yet reviewed, or removed.
var hiddenLink = `(EXISTS (SELECT 1 FROM blocked_links b WHERE b.url = d.url)
	OR (d.submitted_by IS NOT NULL AND d.reviewed_at IS NULL
		AND (SELECT count(*) FROM link_reports r WHERE r.url = d.url) >= ` + strconv.Itoa(hideAfter) + `))`

var (
	ErrNoLink  = errors.New("no such shared link")
	ErrBlocked = errors.New("link was removed by a moderator")
)

// Shared returns a link a member added, if visitors can currently see it.
func (s *Store) Shared(ctx context.Context, url string) (SharedLink, error) {
	var l SharedLink
	err := s.DB.QueryRowContext(ctx, `SELECT url, source, title, address, starts_at FROM discovered_events d
		WHERE url = $1 AND submitted_by IS NOT NULL AND ends_at > now() AND NOT `+hiddenLink, url).
		Scan(&l.URL, &l.Source, &l.Title, &l.Address, &l.StartsAt)
	if errors.Is(err, sql.ErrNoRows) {
		return l, ErrNoLink
	}
	return l, err
}

// Report records a member's complaint. Reporting twice changes the reason
// but still counts once.
func (s *Store) Report(ctx context.Context, userID, url, reason string) error {
	res, err := s.DB.ExecContext(ctx, `
		INSERT INTO link_reports (url, reporter, reason)
		SELECT url, $2::uuid, $3 FROM discovered_events WHERE url = $1 AND submitted_by IS NOT NULL
		ON CONFLICT (url, reporter) DO UPDATE SET reason = $3, reported_at = now()`, url, userID, reason)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return errors.Join(ErrNoLink, err)
	}
	return nil
}

// ModeratedLink is a shared link as a moderator sees it.
type ModeratedLink struct {
	SharedLink
	By      string
	Reports int
	Reasons []string // each distinct reason once
}

// ForReview lists every current shared link, the most reported first.
func (s *Store) ForReview(ctx context.Context) ([]ModeratedLink, error) {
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
	var links []ModeratedLink
	for rows.Next() {
		var l ModeratedLink
		if err := rows.Scan(&l.URL, &l.Source, &l.Title, &l.Address, &l.StartsAt, &l.Hidden, &l.By, &l.Reports, pq.Array(&l.Reasons)); err != nil {
			return nil, err
		}
		links = append(links, l)
	}
	return links, rows.Err()
}

// Keep clears a link's reports and shows it again if they had hidden it.
func (s *Store) Keep(ctx context.Context, url string) error {
	return s.moderate(ctx, url, `UPDATE discovered_events SET reviewed_at = now() WHERE url = $1 AND submitted_by IS NOT NULL`)
}

// Remove takes a shared link down and stops it being shared again.
func (s *Store) Remove(ctx context.Context, url string) error {
	return s.moderate(ctx, url,
		`DELETE FROM discovered_events WHERE url = $1 AND submitted_by IS NOT NULL`,
		`INSERT INTO blocked_links (url) VALUES ($1) ON CONFLICT DO NOTHING`)
}

// moderate runs a decision and clears the reports it answers. The first
// statement must find the link.
func (s *Store) moderate(ctx context.Context, url string, statements ...string) error {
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
		if n, err := res.RowsAffected(); i == 0 && (err != nil || n == 0) {
			return errors.Join(ErrNoLink, err)
		}
	}
	return tx.Commit()
}

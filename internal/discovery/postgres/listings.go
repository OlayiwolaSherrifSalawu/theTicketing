// Package postgres stores listings, shared links and reports in PostgreSQL.
package postgres

import (
	"context"
	"database/sql"
	"errors"
	"time"

	discovery "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/discovery/domain"
)

const queryTimeout = 3 * time.Second

// Listings implements discovery.Listings.
type Listings struct{ DB *sql.DB }

var _ discovery.Listings = (*Listings)(nil)

func (s *Listings) Claim(ctx context.Context, city string) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	var won string
	err := s.DB.QueryRowContext(ctx, `
		INSERT INTO discovery_runs AS r (city, started_at) VALUES ($1, now())
		ON CONFLICT (city) DO UPDATE SET started_at = now(), finished_at = NULL
		WHERE r.started_at < now() - CASE WHEN r.ok AND r.finished_at IS NOT NULL THEN $2::float8 ELSE $3::float8 END * interval '1 second'
		RETURNING city`, city, discovery.RefreshEvery.Seconds(), discovery.RetryAfter.Seconds()).Scan(&won)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// Save runs as long as ctx allows: a city can have hundreds of listings.
func (s *Listings) Save(ctx context.Context, city string, events []discovery.Event, ok bool) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, e := range events {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO discovered_events (url, source, city, title, venue, address, lat, lng,
				starts_at, ends_at, has_time, image_url, category, is_free)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)
			ON CONFLICT (url) DO UPDATE SET source = $2, city = $3, title = $4, venue = $5, address = $6,
				lat = $7, lng = $8, starts_at = $9, ends_at = $10, has_time = $11, image_url = $12,
				category = COALESCE(NULLIF($13, ''), discovered_events.category),
				is_free = COALESCE($14, discovered_events.is_free), seen_at = now()`,
			e.URL, e.Source, city, e.Title, e.Venue, e.Address, e.Lat, e.Lng,
			e.StartsAt, e.EndsAt, e.HasTime, e.ImageURL, e.Category, e.IsFree); err != nil {
			return err
		}
	}
	if ok {
		// Drop what has ended, and what its source stopped listing. Links
		// members shared aren't in any listing, so they stay until they end.
		if _, err := tx.ExecContext(ctx, `DELETE FROM discovered_events
			WHERE city = $1 AND (ends_at < now() OR (submitted_by IS NULL AND seen_at < now() - interval '3 days'))`, city); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE discovery_runs SET finished_at = now(), ok = $2 WHERE city = $1`, city, ok); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Listings) Status(ctx context.Context, city string) (discovery.Status, error) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	var running, have bool
	err := s.DB.QueryRowContext(ctx, `SELECT
		COALESCE((SELECT finished_at IS NULL AND started_at > now() - $2::float8 * interval '1 second' FROM discovery_runs WHERE city = $1), false),
		COALESCE((SELECT ok FROM discovery_runs WHERE city = $1), false)
			OR EXISTS (SELECT 1 FROM discovered_events WHERE city = $1 AND submitted_by IS NULL)`, city, discovery.RunTimeout.Seconds()).Scan(&running, &have)
	return discovery.Status{Loading: running && !have, Failed: !running && !have}, err
}

func (s *Listings) Search(ctx context.Context, q discovery.Query) ([]discovery.Event, error) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	null := func(t time.Time) any {
		if t.IsZero() {
			return nil
		}
		return t
	}
	rows, err := s.DB.QueryContext(ctx, `
		SELECT * FROM (
			SELECT url, source, city, title, venue, address, lat, lng, starts_at, ends_at, has_time,
				image_url, category, is_free, submitted_by IS NOT NULL,
				2 * 6371 * asin(least(1, sqrt(power(sin(radians(lat - $1) / 2), 2)
					+ cos(radians($1)) * cos(radians(lat)) * power(sin(radians(lng - $2) / 2), 2)))) AS km
			FROM discovered_events d
			WHERE NOT `+hiddenLink+` AND ($4 = '' OR city = $4) AND ends_at > now()
				AND ($5 = '' OR strpos(lower(title || ' ' || venue), lower($5)) > 0)
				AND ($6 = '' OR category = $6)
				AND ($7::boolean IS NULL OR is_free = $7)
				AND ($8::timestamptz IS NULL OR ends_at > $8)
				AND ($9::timestamptz IS NULL OR starts_at < $9)
		) e WHERE km <= $3
		ORDER BY greatest(starts_at, date_trunc('day', now())), km LIMIT $10`,
		q.Lat, q.Lng, q.RadiusKm, q.City, q.Text, q.Category, q.Free, null(q.From), null(q.To), q.Limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	events := []discovery.Event{}
	for rows.Next() {
		var e discovery.Event
		if err := rows.Scan(&e.URL, &e.Source, &e.City, &e.Title, &e.Venue, &e.Address, &e.Lat, &e.Lng,
			&e.StartsAt, &e.EndsAt, &e.HasTime, &e.ImageURL, &e.Category, &e.IsFree, &e.Shared, &e.DistanceKm); err != nil {
			return nil, err
		}
		events = append(events, e)
	}
	return events, rows.Err()
}

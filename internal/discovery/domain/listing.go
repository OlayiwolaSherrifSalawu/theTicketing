// Package domain holds what discovery knows: listings of events on other
// sites, the places they can be searched from, and the rules for links that
// members share and report.
package domain

import (
	"context"
	"html"
	"net/url"
	"strings"
	"time"
)

const (
	RefreshEvery = 12 * time.Hour
	RetryAfter   = 15 * time.Minute // after a failed or crashed run
	RunTimeout   = 5 * time.Minute  // the longest a fetch may take
)

// Categories are what a listing can be filed under. They match the ones our
// own events use, so one filter covers both.
var Categories = []string{"Music", "Gospel", "Shows", "Movies", "Food", "Tech", "Business", "Arts", "Sports"}

// Event is one listing found on another site.
type Event struct {
	URL, Source, City     string
	Title, Venue, Address string
	Lat, Lng              float64
	StartsAt, EndsAt      time.Time
	HasTime               bool // false when the source gave only a date
	ImageURL, Category    string
	IsFree                *bool // nil when unknown
	DistanceKm            float64
	Shared                bool // added by a member rather than found by us
}

// Status says how complete a city's listings are.
type Status struct {
	Loading bool // the first fetch is still running
	Failed  bool // nothing has ever been fetched successfully
}

// Query narrows a search. Zero values mean "any".
type Query struct {
	Lat, Lng, RadiusKm float64
	City               string // a city key; empty searches across cities
	Text, Category     string
	Free               *bool
	From, To           time.Time // events happening at any point in the window
	Limit              int
}

// Listings stores the events found for each city.
type Listings interface {
	// Claim marks a city as being fetched, if it is due. Only one caller
	// wins, even across several servers.
	Claim(ctx context.Context, city string) (bool, error)
	// Save stores a fetch. When ok is false it records the failure and
	// keeps the previous listings.
	Save(ctx context.Context, city string, events []Event, ok bool) error
	Status(ctx context.Context, city string) (Status, error)
	// Search lists matching events that haven't ended, soonest first.
	Search(ctx context.Context, q Query) ([]Event, error)
}

// Finder looks a city's events up on other sites. When only some sites
// answer it returns their events together with an error. No events means
// nothing was read.
type Finder interface {
	City(ctx context.Context, c *City) ([]Event, error)
}

// Window turns a "when" choice (today, weekend or week) into a time range in
// now's timezone. Zero times mean no limit.
func Window(when string, now time.Time) (from, to time.Time) {
	midnight := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	switch when {
	case "today":
		return now, midnight.AddDate(0, 0, 1)
	case "week":
		return now, midnight.AddDate(0, 0, 7)
	case "weekend": // Friday evening to the end of Sunday
		daysToMonday := (8 - int(now.Weekday())) % 7
		if daysToMonday == 0 {
			daysToMonday = 7
		}
		to = midnight.AddDate(0, 0, daysToMonday)
		from = to.AddDate(0, 0, -3).Add(17 * time.Hour)
		if now.After(from) {
			from = now
		}
		return from, to
	}
	return time.Time{}, time.Time{}
}

// CleanText decodes entities, collapses whitespace and limits length.
func CleanText(s string, limit int) string {
	s = strings.Join(strings.Fields(strings.ToValidUTF8(html.UnescapeString(s), "")), " ")
	s = strings.ReplaceAll(s, "\x00", "")
	if r := []rune(s); len(r) > limit {
		s = string(r[:limit-1]) + "…"
	}
	return s
}

// WebURL returns s if it is an absolute https link, else "".
func WebURL(s string) string {
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return ""
	}
	return s
}

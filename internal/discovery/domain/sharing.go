package domain

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	// MaxSharedPerDay keeps one account from flooding the listings.
	MaxSharedPerDay = 10
	// HideAfter is how many members must report a shared link before it is
	// hidden until a moderator looks at it.
	HideAfter = 3

	maxYearsAhead = 2
)

// ReportReasons are what a member can say is wrong with a shared link.
var ReportReasons = []string{"Scam or misleading", "Spam, or not an event", "Wrong date, place or price", "Offensive"}

var (
	ErrAlreadyListed = errors.New("link already listed")
	ErrTooManyShared = errors.New("daily limit of shared links reached")
	ErrNoLink        = errors.New("no such shared link")
	ErrBlocked       = errors.New("link was removed by a moderator")
	ErrBadReason     = errors.New("not one of the reasons for a report")
)

// InvalidError says which part of a submission is wrong, in words that can
// be shown to the member.
type InvalidError struct {
	Field   string
	Message string
}

func (e *InvalidError) Error() string { return e.Message }

// SharedLink is one row of a member's own list.
type SharedLink struct {
	URL, Source, Title, Address string
	StartsAt                    time.Time
	Hidden                      bool // reported, and waiting for a moderator
}

// LocalStart is when the event starts, on the clock where it takes place.
func (l SharedLink) LocalStart() time.Time {
	if p, ok := FindPlace(l.Address); ok {
		return l.StartsAt.In(p.City.Zone)
	}
	return l.StartsAt.UTC()
}

// ModeratedLink is a shared link as a moderator sees it.
type ModeratedLink struct {
	SharedLink
	By      string
	Reports int
	Reasons []string // each distinct reason once
}

// Links stores the links members share, and the reports about them. Reports
// belong to the address, so re-adding a link doesn't shake them off.
type Links interface {
	// SharedToday counts what a member shared in the last 24 hours.
	SharedToday(ctx context.Context, userID string) (int, error)
	Blocked(ctx context.Context, url string) (bool, error)
	// Add lists an event. A link that is already listed is left as it is,
	// with ErrAlreadyListed, unless that listing is over.
	Add(ctx context.Context, userID string, e Event) error
	// SharedBy lists a member's links to events that haven't ended.
	SharedBy(ctx context.Context, userID string) ([]SharedLink, error)
	// Delete removes a link if this member added it, else ErrNoLink.
	Delete(ctx context.Context, userID, url string) error

	// Visible returns a shared link that visitors can currently see.
	Visible(ctx context.Context, url string) (SharedLink, error)
	// Report records a complaint. Reporting twice changes the reason but
	// still counts once.
	Report(ctx context.Context, userID, url, reason string) error
	// ForReview lists every current shared link, the most reported first.
	ForReview(ctx context.Context) ([]ModeratedLink, error)
	// Keep clears a link's reports and shows it again if they had hidden it.
	Keep(ctx context.Context, url string) error
	// Block takes a link down and stops it being shared again.
	Block(ctx context.Context, url string) error
}

// Submission is an event as a member describes it, all as typed.
type Submission struct {
	URL, Title, Place, Venue, Date, Time, EndDate string
	Category, Price, ImageURL                     string
}

// Event checks the details, giving an *InvalidError for the first one that
// is wrong. Dates are read as local to the place, so it doesn't matter where
// the person adding the link is.
func (s Submission) Event(now time.Time) (Event, error) {
	invalid := func(field, message string) (Event, error) { return Event{}, &InvalidError{field, message} }
	link, err := CleanLink(s.URL)
	if err != nil {
		return invalid("url", "That link doesn't work here. Use a different one.")
	}
	if s.Title == "" || utf8.RuneCountInString(s.Title) > 255 {
		return invalid("title", "Event name is required (max 255 characters).")
	}
	place, ok := FindPlace(s.Place)
	if !ok {
		return invalid("place", "Choose the place nearest the event.")
	}
	zone := place.City.Zone
	day, err := time.ParseInLocation(time.DateOnly, s.Date, zone)
	if err != nil {
		return invalid("date", "Choose the date it starts.")
	}
	start, end := day, day.AddDate(0, 0, 1)
	if s.Time != "" {
		t, err := time.Parse("15:04", s.Time)
		if err != nil {
			return invalid("time", "Enter a time like 19:00.")
		}
		start = time.Date(day.Year(), day.Month(), day.Day(), t.Hour(), t.Minute(), 0, 0, zone)
		end = start.Add(3 * time.Hour)
	}
	if s.EndDate != "" {
		last, err := time.ParseInLocation(time.DateOnly, s.EndDate, zone)
		if err != nil || last.Before(day) {
			return invalid("endDate", "The last day can't be before the first.")
		}
		if last.After(day) {
			end = last.AddDate(0, 0, 1)
		}
	}
	switch {
	case !end.After(now):
		return invalid("date", "That date has passed.")
	case end.After(now.AddDate(maxYearsAhead, 0, 0)):
		return invalid("date", "Events can be at most two years ahead.")
	}
	if !slices.Contains(Categories, s.Category) {
		return invalid("category", "Choose a category.")
	}
	var free *bool
	if s.Price == "free" || s.Price == "paid" {
		isFree := s.Price == "free"
		free = &isFree
	}
	image := s.ImageURL
	if len(image) > 2000 || !strings.HasPrefix(image, "https://") || WebURL(image) == "" {
		image = ""
	}
	venue := s.Venue
	if utf8.RuneCountInString(venue) > 255 {
		venue = string([]rune(venue)[:255])
	}
	address := place.Name
	if place.Name != place.City.Name {
		address += ", " + place.City.Name
	}
	return Event{
		URL: link, Source: SiteName(link), City: place.City.Key,
		Title: s.Title, Venue: venue, Address: address, Lat: place.Lat, Lng: place.Lng,
		StartsAt: start, EndsAt: end, HasTime: s.Time != "", ImageURL: image, Category: s.Category, IsFree: free,
	}, nil
}

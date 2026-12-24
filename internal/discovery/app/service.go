// Package app holds what people can do with events on other sites: search
// them near a place, share a link to one, report it and moderate it.
package app

import (
	"context"
	"log"
	"net/url"
	"slices"
	"time"

	discovery "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/discovery/domain"
)

// Service keeps each city's listings fresh and answers searches from the
// store, so a visitor never waits on another site.
type Service struct {
	Listings discovery.Listings
	Links    discovery.Links
	Finder   discovery.Finder
	Pages    discovery.PageReader
	Log      *log.Logger

	lookups lookupLimit
}

// Refresh starts a background fetch if the city's listings are missing or
// stale, and reports what is available meanwhile.
func (s *Service) Refresh(ctx context.Context, c *discovery.City) (discovery.Status, error) {
	won, err := s.Listings.Claim(ctx, c.Key)
	if err != nil {
		return discovery.Status{}, err
	}
	if won {
		go s.fetch(c)
	}
	return s.Listings.Status(ctx, c.Key)
}

func (s *Service) fetch(c *discovery.City) {
	defer func() {
		if p := recover(); p != nil {
			s.Log.Printf("discover %s: panic: %v", c.Key, p)
		}
	}()
	// Detached from the request: the visitor may leave before it's done.
	ctx, cancel := context.WithTimeout(context.Background(), discovery.RunTimeout)
	defer cancel()
	events, err := s.Finder.City(ctx, c)
	if err != nil {
		s.Log.Printf("discover %s: %v", c.Key, err)
	}
	saveCtx, cancelSave := context.WithTimeout(context.Background(), discovery.RunTimeout)
	defer cancelSave()
	if err := s.Listings.Save(saveCtx, c.Key, events, events != nil); err != nil {
		s.Log.Printf("discover %s: saving: %v", c.Key, err)
		return
	}
	s.Log.Printf("discover %s: %d events", c.Key, len(events))
}

// Search lists matching events that haven't ended, soonest first.
func (s *Service) Search(ctx context.Context, q discovery.Query) ([]discovery.Event, error) {
	return s.Listings.Search(ctx, q)
}

// LookUp returns what the page behind a cleaned link says about its event.
// An error other than ErrTooManyLookups means the page couldn't be read, and
// the member can still type the details.
func (s *Service) LookUp(ctx context.Context, userID, link string) (discovery.PageDetails, error) {
	u, err := url.Parse(link)
	if err != nil {
		return discovery.PageDetails{}, discovery.ErrBadLink
	}
	if err := discovery.CheckReadable(u); err != nil {
		return discovery.PageDetails{}, err
	}
	if !s.lookups.allow(userID, time.Now()) {
		return discovery.PageDetails{}, discovery.ErrTooManyLookups
	}
	return s.Pages.Read(ctx, link)
}

// Share lists an event a member describes. Bad details give a
// *discovery.InvalidError.
func (s *Service) Share(ctx context.Context, userID string, sub discovery.Submission) error {
	e, err := sub.Event(time.Now())
	if err != nil {
		return err
	}
	today, err := s.Links.SharedToday(ctx, userID)
	if err != nil {
		return err
	}
	if today >= discovery.MaxSharedPerDay {
		return discovery.ErrTooManyShared
	}
	blocked, err := s.Links.Blocked(ctx, e.URL)
	if err != nil {
		return err
	}
	if blocked {
		return discovery.ErrBlocked
	}
	return s.Links.Add(ctx, userID, e)
}

// SharedBy lists a member's links to events that haven't ended.
func (s *Service) SharedBy(ctx context.Context, userID string) ([]discovery.SharedLink, error) {
	return s.Links.SharedBy(ctx, userID)
}

// Unshare removes a link, if this member is the one who added it.
func (s *Service) Unshare(ctx context.Context, userID, url string) error {
	return s.Links.Delete(ctx, userID, url)
}

// SharedLink returns a link a member added, if visitors can currently see it.
func (s *Service) SharedLink(ctx context.Context, url string) (discovery.SharedLink, error) {
	return s.Links.Visible(ctx, url)
}

// Report records a member's complaint about a shared link.
func (s *Service) Report(ctx context.Context, userID, url, reason string) error {
	if !slices.Contains(discovery.ReportReasons, reason) {
		return discovery.ErrBadReason
	}
	return s.Links.Report(ctx, userID, url, reason)
}

// The rest is for the moderator. Callers check who that is.

// ForReview lists every current shared link, the most reported first.
func (s *Service) ForReview(ctx context.Context) ([]discovery.ModeratedLink, error) {
	return s.Links.ForReview(ctx)
}

// Keep clears a link's reports and shows it again if they had hidden it.
func (s *Service) Keep(ctx context.Context, url string) error { return s.Links.Keep(ctx, url) }

// Block takes a shared link down and stops it being shared again.
func (s *Service) Block(ctx context.Context, url string) error { return s.Links.Block(ctx, url) }

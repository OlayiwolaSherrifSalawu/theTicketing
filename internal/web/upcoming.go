package web

import (
	"cmp"
	"context"
	"fmt"
	"hash/fnv"
	"net/http"
	"slices"
	"strings"
	"time"

	discovery "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/discovery/domain"
	ticketing "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/ticketing/domain"
	"github.com/OlayiwolaSherrifSalawu/theTicketing.git/web"
)

const (
	homeRadius   = 50  // km around defaultPlace
	homeListings = 100 // read before dropping the ones already under way
)

// upcoming is what's on next: events published here and listings from other
// sites around defaultPlace, in date order. Sample events only fill in when
// there is nothing real to show.
func (a *Application) upcoming(r *http.Request, limit int) ([]EventCard, error) {
	ctx, now := r.Context(), time.Now()
	events, err := a.Ticketing.List(ctx, ticketing.Filter{Upcoming: true, Real: true, Limit: limit})
	if err != nil {
		return nil, err
	}
	cards := buildEventCards(events)
	a.addFriends(r, cards)
	found, err := a.listings(ctx, now)
	if err != nil {
		a.logError(err) // the page is still worth showing with our own events
	}
	cards = append(cards, found...)
	slices.SortStableFunc(cards, func(x, y EventCard) int { return x.StartTime.Compare(y.StartTime) })
	if len(cards) > 0 {
		return cards[:min(len(cards), limit)], nil
	}
	samples, err := a.Ticketing.List(ctx, ticketing.Filter{Upcoming: true, Limit: limit})
	return buildEventCards(samples), err
}

// listings are the events other sites list around defaultPlace that have yet
// to start. Links members shared are left to the Near you page, where people
// can report them.
func (a *Application) listings(ctx context.Context, now time.Time) ([]EventCard, error) {
	place, _ := discovery.FindPlace(defaultPlace)
	if _, err := a.Discovery.Refresh(ctx, place.City); err != nil {
		return nil, err
	}
	found, err := a.Discovery.Search(ctx, discovery.Query{
		Lat: place.Lat, Lng: place.Lng, RadiusKm: homeRadius, City: place.City.Key, Limit: homeListings,
	})
	if err != nil {
		return nil, err
	}
	return listingCards(found, place.City.Zone, now), nil
}

func listingCards(found []discovery.Event, zone *time.Location, now time.Time) []EventCard {
	local := now.In(zone)
	today := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, zone)
	seen := map[string]bool{} // one event can be listed more than once
	cards := []EventCard{}
	for _, e := range found {
		starts := e.StartsAt.In(zone)
		key := strings.ToLower(e.Title) + starts.Format(time.DateOnly)
		if e.Shared || seen[key] || starts.Before(today) || (e.HasTime && !starts.After(now)) {
			continue
		}
		seen[key] = true
		h := fnv.New64a()
		h.Write([]byte(e.URL))
		c := EventCard{
			ID:         fmt.Sprintf("x%x", h.Sum64()),
			URL:        e.URL,
			Source:     e.Source,
			Name:       e.Title,
			Location:   cmp.Or(e.Venue, e.Address, defaultPlace),
			StartTime:  e.StartsAt,
			Category:   e.Category,
			PriceLabel: listingPrice(e.IsFree),
			Poster:     web.Poster{At: starts, Local: e.HasTime},
		}
		c.ImageURL = cmp.Or(e.ImageURL, web.Photo(e.Category, c.ID))
		cards = append(cards, c)
	}
	return cards
}

// listingPrice is all that other sites' listings say about the price.
func listingPrice(free *bool) string {
	switch {
	case free == nil:
		return "See price"
	case *free:
		return "Free"
	default:
		return "Paid"
	}
}

package api

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/OlayiwolaSherrifSalawu/theTicketing.git/pkg/discover"
	"github.com/OlayiwolaSherrifSalawu/theTicketing.git/pkg/model"
	"github.com/OlayiwolaSherrifSalawu/theTicketing.git/pkg/model/theticket"
)

const (
	defaultPlace  = "Lagos"
	placeCookie   = "place"
	defaultRadius = 10
	maxFound      = 60
	maxOwnEvents  = 6
)

var radiusChoices = []int{5, 10, 25, 50}

// discoverSearch is the "Near you" form, as submitted.
type discoverSearch struct {
	Place    string // what to show in the box
	Lat, Lng string // set when the visitor shared their location
	Radius   int
	Text     string
	Category string
	Price    string // "", "free" or "paid"
	When     string // "", "today", "weekend" or "week"
}

type foundCard struct {
	discover.Event
	PriceLabel string
	Distance   string
	DayLabel   string // for listings with no start time
}

// DiscoverHandler shows events around a place: ours first, then listings
// found on other sites. htmx requests get just the results.
func (a *Application) DiscoverHandler(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	s := discoverSearch{
		Place: strings.TrimSpace(q.Get("place")), Text: strings.TrimSpace(q.Get("q")),
		Radius: defaultRadius, Price: q.Get("price"), When: q.Get("when"),
	}
	if km, err := strconv.Atoi(q.Get("km")); err == nil && slices.Contains(radiusChoices, km) {
		s.Radius = km
	}
	if slices.Contains(EventCategories, q.Get("category")) {
		s.Category = q.Get("category")
	}

	data := a.pageData(r, "discover")
	if s.Place == "" {
		s.Place = lastPlace(r)
	}
	place, known := a.searchPlace(r, &s)
	data["Search"] = &s
	data["Known"] = known
	data["Places"] = discover.Places
	data["Categories"] = EventCategories
	data["Radii"] = radiusChoices
	if known {
		if err := a.discoverResults(r, s, place, data); err != nil {
			a.serverError(w, err)
			return
		}
		http.SetCookie(w, &http.Cookie{
			Name: placeCookie, Value: url.QueryEscape(place.Name), Path: "/discover", MaxAge: 365 * 24 * 3600,
			HttpOnly: true, Secure: a.SecureCookies, SameSite: http.SameSiteLaxMode,
		})
	}

	w.Header().Add("Vary", "HX-Request")
	if r.Header.Get("HX-Request") != "" {
		if err := a.Templates.RenderPartial(w, http.StatusOK, "discover.tmpl", "discover_results", data); err != nil {
			a.serverError(w, err)
		}
		return
	}
	a.render(w, http.StatusOK, "discover.tmpl", data)
}

// lastPlace is where this visitor last searched, or the default.
func lastPlace(r *http.Request) string {
	if c, err := r.Cookie(placeCookie); err == nil {
		if name, err := url.QueryUnescape(c.Value); err == nil {
			if p, ok := discover.FindPlace(name); ok {
				return p.Name
			}
		}
	}
	return defaultPlace
}

// searchPlace decides where to look: shared coordinates, then the place
// named in s.
func (a *Application) searchPlace(r *http.Request, s *discoverSearch) (discover.Place, bool) {
	lat, err1 := strconv.ParseFloat(r.URL.Query().Get("lat"), 64)
	lng, err2 := strconv.ParseFloat(r.URL.Query().Get("lng"), 64)
	if err1 == nil && err2 == nil && math.Abs(lat) <= 90 && math.Abs(lng) <= 180 {
		place, ok := discover.NearestPlace(lat, lng)
		if !ok {
			s.Place = "your location"
			return place, false
		}
		s.Place, s.Lat, s.Lng = place.Name, r.URL.Query().Get("lat"), r.URL.Query().Get("lng")
		place.Lat, place.Lng = lat, lng
		return place, true
	}
	place, ok := discover.FindPlace(s.Place)
	if ok {
		s.Place = place.Name
	}
	return place, ok
}

func (a *Application) discoverResults(r *http.Request, s discoverSearch, place discover.Place, data map[string]any) error {
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()

	from, to := whenWindow(s.When, time.Now().In(place.City.Zone))
	var free *bool
	if s.Price == "free" || s.Price == "paid" {
		isFree := s.Price == "free"
		free = &isFree
	}

	status, err := a.Discover.Refresh(ctx, place.City)
	if err != nil {
		return err
	}
	found, err := a.Discover.Store.Search(ctx, discover.Query{
		Lat: place.Lat, Lng: place.Lng, RadiusKm: float64(s.Radius),
		Text: s.Text, Category: s.Category, Free: free, From: from, To: to, Limit: maxFound,
	})
	if err != nil {
		return err
	}
	cards := make([]foundCard, 0, len(found))
	for _, e := range found {
		cards = append(cards, newFoundCard(e, place.City.Zone))
	}

	// Our own events have no coordinates, so match on the location text.
	mine, err := a.TheTicket.GetAllEvents(ctx, theticket.EventFilter{
		Name: s.Text, Location: place.Name, Category: s.Category, Upcoming: true, Limit: theticket.MaxPageSize,
	})
	if err != nil {
		return err
	}
	mine = slices.DeleteFunc(mine, func(e *model.Event) bool {
		return (free != nil && *free != (e.PriceCents == 0)) || (!to.IsZero() && !e.StartTime.Before(to)) || e.StartTime.Before(from)
	})
	data["Own"] = buildEventCards(mine[:min(len(mine), maxOwnEvents)])
	data["Found"] = cards
	data["Status"] = status
	data["PollURL"] = "/discover?" + r.URL.Query().Encode()
	data["XURL"] = "https://x.com/search?" + url.Values{"q": {strings.TrimSpace(place.Name + " " + strings.ToLower(s.Category) + " event")}, "f": {"live"}}.Encode()
	data["InstagramURL"] = "https://www.instagram.com/explore/tags/" + strings.ToLower(strings.ReplaceAll(place.Name, " ", "")) + "events/"
	return nil
}

// whenWindow turns the "when" choice into a time range in the place's own
// timezone. Zero times mean no limit.
func whenWindow(when string, now time.Time) (from, to time.Time) {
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

func newFoundCard(e discover.Event, zone *time.Location) foundCard {
	c := foundCard{Event: e, PriceLabel: "See price", DayLabel: e.StartsAt.In(zone).Format("Mon, 2 Jan 2006")}
	if e.IsFree != nil {
		c.PriceLabel = "Paid"
		if *e.IsFree {
			c.PriceLabel = "Free"
		}
	}
	c.Distance = "Under 1 km away"
	if e.DistanceKm >= 1 {
		c.Distance = fmt.Sprintf("%.0f km away", e.DistanceKm)
	}
	if e.Shared { // placed at the centre of its area, not at the venue
		c.Distance = "Nearby"
		if e.DistanceKm >= 1 {
			c.Distance = fmt.Sprintf("About %.0f km away", e.DistanceKm)
		}
	}
	return c
}

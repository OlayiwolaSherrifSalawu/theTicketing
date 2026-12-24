// Package sites reads events from other websites. It takes only the schema.org
// data and link previews those sites publish for machines, keeps the facts
// (name, date, place), and links back to the original.
package sites

import (
	"encoding/json"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	discovery "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/discovery/domain"
)

var ldScript = regexp.MustCompile(`(?is)<script[^>]*application/ld\+json[^>]*>(.*?)</script>`)

// parse extracts the in-person events of a listing page. Entries missing a
// name, link, date or coordinates, or in another country, are skipped.
func parse(page []byte, source string, c *discovery.City) []discovery.Event {
	var events []discovery.Event
	eachEvent(page, func(v map[string]any) {
		if e, ok := toEvent(v, source, c); ok {
			events = append(events, e)
		}
	})
	return events
}

// eachEvent calls fn with every named schema.org event on a page.
func eachEvent(page []byte, fn func(map[string]any)) {
	var walk func(v any)
	walk = func(v any) {
		switch v := v.(type) {
		case []any:
			for _, item := range v {
				walk(item)
			}
		case map[string]any:
			if strings.HasSuffix(str(v["@type"]), "Event") && str(v["name"]) != "" {
				fn(v)
				return
			}
			for _, item := range v {
				walk(item)
			}
		}
	}
	for _, m := range ldScript.FindAllSubmatch(page, -1) {
		var doc any
		if json.Unmarshal(m[1], &doc) == nil {
			walk(doc)
		}
	}
}

func toEvent(v map[string]any, source string, c *discovery.City) (discovery.Event, bool) {
	loc := object(v["location"])
	addr, geo := object(loc["address"]), object(loc["geo"])
	if !strings.EqualFold(str(addr["addressCountry"]), c.Country) {
		return discovery.Event{}, false
	}
	if s := str(v["eventStatus"]); strings.HasSuffix(s, "Cancelled") || strings.HasSuffix(s, "Postponed") {
		return discovery.Event{}, false
	}
	lat, ok1 := number(geo["latitude"])
	lng, ok2 := number(geo["longitude"])
	start, hasTime, ok3 := parseDate(str(v["startDate"]), c.Zone)
	link := discovery.WebURL(str(v["url"]))
	if !ok1 || !ok2 || !ok3 || link == "" || math.Abs(lat) > 90 || math.Abs(lng) > 180 {
		return discovery.Event{}, false
	}
	end, endHasTime, ok := parseDate(str(v["endDate"]), c.Zone)
	switch {
	case !ok && hasTime:
		end = start.Add(3 * time.Hour)
	case !ok:
		end = start.AddDate(0, 0, 1)
	case !endHasTime:
		end = end.AddDate(0, 0, 1) // the end date itself counts
	}
	if end.Before(start) {
		end = start
	}

	e := discovery.Event{
		URL: link, Source: source, City: c.Key,
		Title: discovery.CleanText(str(v["name"]), 255), Venue: discovery.CleanText(str(loc["name"]), 255),
		Address:  discovery.CleanText(joinDistinct(str(addr["streetAddress"]), str(addr["addressLocality"])), 255),
		Lat:      lat,
		Lng:      lng,
		StartsAt: start, EndsAt: end, HasTime: hasTime,
		ImageURL: discovery.WebURL(first(v["image"])),
		IsFree:   offersFree(v["offers"]),
	}
	return e, e.Title != ""
}

// offersFree is true when every offer costs nothing, false when any has a
// price, and nil when the page doesn't say.
func offersFree(v any) *bool {
	list, ok := v.([]any)
	if !ok {
		if v == nil {
			return nil
		}
		list = []any{v}
	}
	var free *bool
	for _, o := range list {
		p, ok := number(object(o)["price"])
		if !ok {
			continue
		}
		isFree := p == 0 && (free == nil || *free)
		free = &isFree
	}
	return free
}

func parseDate(s string, zone *time.Location) (t time.Time, hasTime, ok bool) {
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, true, true
	}
	if t, err := time.ParseInLocation("2006-01-02T15:04:05", s, zone); err == nil {
		return t, true, true
	}
	t, err := time.ParseInLocation("2006-01-02", s, zone)
	return t, false, err == nil
}

func str(v any) string { s, _ := v.(string); return strings.TrimSpace(s) }

// object returns v as an object, or the first object of a list.
func object(v any) map[string]any {
	if l, ok := v.([]any); ok && len(l) > 0 {
		v = l[0]
	}
	m, _ := v.(map[string]any)
	return m
}

func first(v any) string {
	if l, ok := v.([]any); ok && len(l) > 0 {
		v = l[0]
	}
	return str(v)
}

func number(v any) (float64, bool) {
	switch v := v.(type) {
	case float64:
		return v, true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
		return f, err == nil && !math.IsNaN(f)
	}
	return 0, false
}

func joinDistinct(a, b string) string {
	switch {
	case a == "" || strings.EqualFold(a, b):
		return b
	case b == "":
		return a
	}
	return a + ", " + b
}

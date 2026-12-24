// Package discover finds upcoming events on other sites. It reads only the
// schema.org data those sites publish in their listing pages for machines,
// keeps the facts (name, date, place), and links back to the original.
package discover

import (
	"encoding/json"
	"html"
	"math"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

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

var ldScript = regexp.MustCompile(`(?is)<script[^>]*application/ld\+json[^>]*>(.*?)</script>`)

// parse extracts the in-person events of a listing page. Entries missing a
// name, link, date or coordinates, or in another country, are skipped.
func parse(page []byte, source string, c *City) []Event {
	var events []Event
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

func toEvent(v map[string]any, source string, c *City) (Event, bool) {
	loc := object(v["location"])
	addr, geo := object(loc["address"]), object(loc["geo"])
	if !strings.EqualFold(str(addr["addressCountry"]), c.Country) {
		return Event{}, false
	}
	if s := str(v["eventStatus"]); strings.HasSuffix(s, "Cancelled") || strings.HasSuffix(s, "Postponed") {
		return Event{}, false
	}
	lat, ok1 := number(geo["latitude"])
	lng, ok2 := number(geo["longitude"])
	start, hasTime, ok3 := parseDate(str(v["startDate"]), c.Zone)
	link := webURL(str(v["url"]))
	if !ok1 || !ok2 || !ok3 || link == "" || math.Abs(lat) > 90 || math.Abs(lng) > 180 {
		return Event{}, false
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

	e := Event{
		URL: link, Source: source, City: c.Key,
		Title: clean(str(v["name"]), 255), Venue: clean(str(loc["name"]), 255),
		Address:  clean(joinDistinct(str(addr["streetAddress"]), str(addr["addressLocality"])), 255),
		Lat:      lat,
		Lng:      lng,
		StartsAt: start, EndsAt: end, HasTime: hasTime,
		ImageURL: webURL(first(v["image"])),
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

// webURL returns s if it is an absolute https link, else "".
func webURL(s string) string {
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return ""
	}
	return s
}

// clean decodes entities, collapses whitespace and limits length.
func clean(s string, limit int) string {
	s = strings.Join(strings.Fields(strings.ToValidUTF8(html.UnescapeString(s), "")), " ")
	s = strings.ReplaceAll(s, "\x00", "")
	if r := []rune(s); len(r) > limit {
		s = string(r[:limit-1]) + "…"
	}
	return s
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

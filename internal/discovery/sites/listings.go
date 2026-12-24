package sites

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	discovery "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/discovery/domain"
)

const (
	userAgent   = "Mozilla/5.0 (compatible; EventDiscoveryBot/1.0)"
	maxPageSize = 5 << 20
)

// Fetcher downloads a city's listing pages, one at a time with a pause
// between requests so no site sees a burst.
type Fetcher struct {
	Client     *http.Client
	Pause      time.Duration
	Eventbrite string // base URLs, replaced in tests
	Luma       string
}

var _ discovery.Finder = (*Fetcher)(nil)

func NewFetcher() *Fetcher {
	return &Fetcher{
		Client:     &http.Client{Timeout: 10 * time.Second},
		Pause:      5 * time.Second,
		Eventbrite: "https://www.eventbrite.com",
		Luma:       "https://luma.com",
	}
}

// listing is one page to read and what being on it says about an event.
type listing struct {
	source, url string
	free        *bool
}

func (f *Fetcher) listings(c *discovery.City) []listing {
	yes, no := true, false
	var out []listing
	if c.Luma != "" {
		out = append(out, listing{"Luma", f.Luma + "/" + c.Luma, nil})
	}
	if c.Eventbrite != "" {
		// Kept to three pages: Eventbrite cuts off clients that ask for
		// many. The free and paid pages are how we learn the price.
		base := f.Eventbrite + "/d/" + c.Eventbrite
		out = append(out,
			listing{"Eventbrite", base + "/events/", nil},
			listing{"Eventbrite", base + "/free--events/", &yes},
			listing{"Eventbrite", base + "/paid--events/", &no},
		)
	}
	return out
}

// City returns the events found for a city. When a source refuses or fails,
// its remaining pages are left alone and the others still count, so events
// can be returned together with an error. No events means nothing was read.
func (f *Fetcher) City(ctx context.Context, c *discovery.City) ([]discovery.Event, error) {
	byURL := map[string]*discovery.Event{}
	order := []string{}
	var errs []error
	failed := map[string]bool{}
	read, last := 0, ""
	for _, l := range f.listings(c) {
		if failed[l.source] {
			continue
		}
		if l.source == last {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(f.Pause):
			}
		}
		last = l.source
		page, err := get(ctx, f.Client, l.url)
		if err != nil {
			failed[l.source] = true
			errs = append(errs, err)
			continue
		}
		read++
		for _, e := range parse(page, l.source, c) {
			known, ok := byURL[e.URL]
			if !ok {
				e.Category = discovery.GuessCategory(e.Title)
				byURL[e.URL] = &e
				order = append(order, e.URL)
				known = &e
			}
			if known.IsFree == nil {
				known.IsFree = l.free
			}
		}
	}
	if read == 0 {
		return nil, fmt.Errorf("no listings for %s: %w", c.Name, errors.Join(errs...))
	}
	events := make([]discovery.Event, 0, len(order))
	for _, u := range order {
		events = append(events, *byURL[u])
	}
	return events, errors.Join(errs...)
}

// get reads one page.
func get(ctx context.Context, client *http.Client, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "text/html")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", url, resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, maxPageSize))
}

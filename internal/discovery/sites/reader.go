package sites

import (
	"context"
	"errors"
	"fmt"
	"html"
	"net"
	"net/http"
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"

	discovery "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/discovery/domain"
)

const (
	readTimeout = 8 * time.Second
	maxReading  = 4 // pages read at once, across everyone
)

// LinkReader reads the page behind a link a member shared. The address comes
// from a stranger, so it only ever connects to public ones.
type LinkReader struct {
	Client *http.Client

	reading chan struct{}
}

var _ discovery.PageReader = (*LinkReader)(nil)

func NewLinkReader() *LinkReader {
	dialer := &net.Dialer{Timeout: 5 * time.Second, Control: publicOnly}
	return newLinkReader(&http.Client{
		Timeout: readTimeout,
		// No proxy: it would do the connecting, and skip the address check.
		Transport: &http.Transport{
			DialContext: dialer.DialContext, TLSHandshakeTimeout: 5 * time.Second,
			MaxIdleConns: maxReading, IdleConnTimeout: 30 * time.Second, ForceAttemptHTTP2: true,
		},
		CheckRedirect: checkRedirect,
	})
}

func newLinkReader(c *http.Client) *LinkReader {
	return &LinkReader{Client: c, reading: make(chan struct{}, maxReading)}
}

func checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 4 {
		return errors.New("too many redirects")
	}
	return discovery.CheckReadable(req.URL)
}

// publicOnly runs after the name is resolved and just before connecting, so
// a host name that points at a private address is caught too.
func publicOnly(_, address string, _ syscall.RawConn) error {
	ap, err := netip.ParseAddrPort(address)
	if err != nil || ap.Port() != 443 || !isPublicAddr(ap.Addr()) {
		return fmt.Errorf("refusing to connect to %s", address)
	}
	return nil
}

var (
	publicV6 = netip.MustParsePrefix("2000::/3")
	reserved = prefixes("0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24",
		"198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4",
		// These can carry a private IPv4 address inside them.
		"2001::/23", "2001:db8::/32", "2002::/16")
)

func prefixes(list ...string) []netip.Prefix {
	out := make([]netip.Prefix, len(list))
	for i, s := range list {
		out[i] = netip.MustParsePrefix(s)
	}
	return out
}

func isPublicAddr(a netip.Addr) bool {
	a = a.Unmap()
	if !a.IsGlobalUnicast() || a.IsPrivate() || (a.Is6() && !publicV6.Contains(a)) {
		return false
	}
	return !slices.ContainsFunc(reserved, func(p netip.Prefix) bool { return p.Contains(a) })
}

// Read returns what the page behind a cleaned link says about its event.
func (l *LinkReader) Read(ctx context.Context, link string) (discovery.PageDetails, error) {
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	select {
	case l.reading <- struct{}{}:
		defer func() { <-l.reading }()
	case <-ctx.Done():
		return discovery.PageDetails{}, ctx.Err()
	}
	page, err := get(ctx, l.Client, link)
	if err != nil {
		return discovery.PageDetails{}, err
	}
	return parseDetails(page), nil
}

// parseDetails reads the page's first event, falling back to the title and
// picture it offers for link previews.
func parseDetails(page []byte) discovery.PageDetails {
	var d discovery.PageDetails
	found := false
	eachEvent(page, func(v map[string]any) {
		if !found {
			found = true
			d = toDetails(v)
		}
	})
	if d.Title == "" {
		d.Title = discovery.CleanText(metaTag(page, "og:title"), 255)
	}
	if d.ImageURL == "" {
		d.ImageURL = discovery.WebURL(html.UnescapeString(metaTag(page, "og:image")))
	}
	d.Category = discovery.GuessCategory(d.Title)
	return d
}

func toDetails(v map[string]any) discovery.PageDetails {
	loc := object(v["location"])
	addr, geo := object(loc["address"]), object(loc["geo"])
	d := discovery.PageDetails{
		Title: discovery.CleanText(str(v["name"]), 255), Venue: discovery.CleanText(str(loc["name"]), 255),
		ImageURL: discovery.WebURL(first(v["image"])), IsFree: offersFree(v["offers"]),
	}

	// Coordinates are the surest guide to the place, then the address.
	zone := time.UTC
	lat, ok1 := number(geo["latitude"])
	lng, ok2 := number(geo["longitude"])
	place, ok := discovery.Place{}, false
	if ok1 && ok2 {
		place, ok = discovery.NearestPlace(lat, lng)
	} else {
		place, ok = discovery.PlaceIn(str(addr["streetAddress"]), str(addr["addressLocality"]), str(loc["address"]), str(addr["addressRegion"]))
		// Names repeat around the world: Maryland is in Lagos, and the US.
		if country := str(addr["addressCountry"]); ok && len(country) == 2 && !strings.EqualFold(country, place.City.Country) {
			ok = false
		}
	}
	if ok {
		d.Place, zone = place.Name, place.City.Zone
	}

	if start, hasTime, ok := parseDate(str(v["startDate"]), zone); ok {
		// Without a known place, keep the clock time the page gave.
		if d.Place != "" {
			start = start.In(zone)
		}
		d.Date = start.Format(time.DateOnly)
		if hasTime {
			d.Time = start.Format("15:04")
		}
		if end, _, ok := parseDate(str(v["endDate"]), zone); ok {
			if d.Place != "" {
				end = end.In(zone)
			}
			// A night out that ends at 4am is still a one-day event.
			if end.Sub(start) >= 24*time.Hour {
				d.EndDate = end.Format(time.DateOnly)
			}
		}
	}
	return d
}

var (
	metaTags = regexp.MustCompile(`(?is)<meta\s[^>]*>`)
	metaAttr = regexp.MustCompile(`(?is)\b(property|name|content)\s*=\s*(?:"([^"]*)"|'([^']*)')`)
)

func metaTag(page []byte, name string) string {
	for _, tag := range metaTags.FindAll(page, -1) {
		var key, content string
		for _, m := range metaAttr.FindAllSubmatch(tag, -1) {
			value := string(m[2]) + string(m[3])
			if strings.EqualFold(string(m[1]), "content") {
				content = value
			} else {
				key = value
			}
		}
		if strings.EqualFold(key, name) {
			return strings.TrimSpace(content)
		}
	}
	return ""
}

package discover

import (
	"context"
	"errors"
	"fmt"
	"html"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	maxLinkLength = 2000
	linkTimeout   = 8 * time.Second
	lookupWindow  = time.Hour
	maxLookups    = 20 // pages one member can have read per window
	maxReading    = 4  // pages read at once, across everyone
)

var (
	ErrBadLink        = errors.New("not a public https link")
	ErrTooManyLookups = errors.New("too many links looked up")
	errNoAutomation   = errors.New("site does not allow automated reading")
)

// closedSites turn automated visitors away, so their pages are never read;
// the member types the details instead.
var closedSites = []string{"x.com", "twitter.com", "t.co", "instagram.com", "facebook.com", "fb.com", "fb.me",
	"threads.net", "threads.com", "tiktok.com", "linkedin.com"}

func isClosed(host string) bool {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	return slices.ContainsFunc(closedSites, func(s string) bool { return host == s || strings.HasSuffix(host, "."+s) })
}

// trackers are query parameters that say who shared a link, not what it
// points to. Dropping them lets the same event be recognised twice.
var trackers = []string{"aff", "fbclid", "gclid", "igsh", "igshid", "mc_cid", "mc_eid", "si"}

// CleanLink turns what a member pasted into the one form we store: https,
// a public host name, and no fragment or tracking parameters.
func CleanLink(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || len(raw) > maxLinkLength {
		return "", ErrBadLink
	}
	if u.Scheme = strings.ToLower(u.Scheme); u.Scheme == "http" {
		u.Scheme = "https"
	}
	if !isPublicLink(u) {
		return "", ErrBadLink
	}
	u.Host = strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	u.Fragment, u.RawFragment = "", ""
	q := u.Query()
	for k := range q {
		if strings.HasPrefix(k, "utm_") || slices.Contains(trackers, k) {
			q.Del(k)
		}
	}
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// isPublicLink accepts https links to a dotted host name on the normal port.
// Where that name leads is checked when connecting; see publicOnly.
func isPublicLink(u *url.URL) bool {
	host := u.Hostname()
	_, err := netip.ParseAddr(host)
	return u.Scheme == "https" && u.User == nil && (u.Port() == "" || u.Port() == "443") &&
		err != nil && strings.Contains(strings.Trim(host, "."), ".") && !strings.ContainsAny(host, " %:")
}

// SiteName is the host a link points to, as shown to visitors.
func SiteName(link string) string {
	u, err := url.Parse(link)
	if err != nil {
		return ""
	}
	return clean(strings.TrimPrefix(u.Hostname(), "www."), 50)
}

// LinkReader reads the page behind a link a member shared. The address comes
// from a stranger, so it only ever connects to public ones, and each member
// gets a limited number of reads.
type LinkReader struct {
	Client *http.Client

	reading chan struct{}
	mu      sync.Mutex
	lookups map[string][]time.Time
}

func NewLinkReader() *LinkReader {
	dialer := &net.Dialer{Timeout: 5 * time.Second, Control: publicOnly}
	return newLinkReader(&http.Client{
		Timeout: linkTimeout,
		// No proxy: it would do the connecting, and skip the address check.
		Transport: &http.Transport{
			DialContext: dialer.DialContext, TLSHandshakeTimeout: 5 * time.Second,
			MaxIdleConns: maxReading, IdleConnTimeout: 30 * time.Second, ForceAttemptHTTP2: true,
		},
		CheckRedirect: checkRedirect,
	})
}

func newLinkReader(c *http.Client) *LinkReader {
	return &LinkReader{Client: c, reading: make(chan struct{}, maxReading), lookups: map[string][]time.Time{}}
}

func checkRedirect(req *http.Request, via []*http.Request) error {
	switch {
	case len(via) >= 4:
		return errors.New("too many redirects")
	case !isPublicLink(req.URL):
		return ErrBadLink
	case isClosed(req.URL.Hostname()):
		return errNoAutomation
	}
	return nil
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

// allow counts a lookup against a member's limit.
func (l *LinkReader) allow(member string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	for m, times := range l.lookups {
		times = slices.DeleteFunc(times, func(t time.Time) bool { return now.Sub(t) >= lookupWindow })
		if len(times) == 0 {
			delete(l.lookups, m)
		} else {
			l.lookups[m] = times
		}
	}
	if len(l.lookups[member]) >= maxLookups {
		return false
	}
	l.lookups[member] = append(l.lookups[member], now)
	return true
}

// Details is what a page says about its event. Any field may be empty.
type Details struct {
	Title, Venue, Place, Category, ImageURL string
	Date, Time, EndDate                     string // as form fields, in the place's timezone
	IsFree                                  *bool
}

// Read returns what the page behind a cleaned link says about its event. An
// error other than ErrTooManyLookups means the page couldn't be read, and
// the member can still type the details.
func (l *LinkReader) Read(ctx context.Context, member, link string) (Details, error) {
	u, err := url.Parse(link)
	if err != nil {
		return Details{}, ErrBadLink
	}
	if isClosed(u.Hostname()) {
		return Details{}, errNoAutomation
	}
	if !l.allow(member, time.Now()) {
		return Details{}, ErrTooManyLookups
	}
	ctx, cancel := context.WithTimeout(ctx, linkTimeout)
	defer cancel()
	select {
	case l.reading <- struct{}{}:
		defer func() { <-l.reading }()
	case <-ctx.Done():
		return Details{}, ctx.Err()
	}
	page, err := (&Fetcher{Client: l.Client}).get(ctx, link)
	if err != nil {
		return Details{}, err
	}
	return parseDetails(page), nil
}

// parseDetails reads the page's first event, falling back to the title and
// picture it offers for link previews.
func parseDetails(page []byte) Details {
	var d Details
	found := false
	eachEvent(page, func(v map[string]any) {
		if !found {
			found = true
			d = toDetails(v)
		}
	})
	if d.Title == "" {
		d.Title = clean(metaTag(page, "og:title"), 255)
	}
	if d.ImageURL == "" {
		d.ImageURL = webURL(html.UnescapeString(metaTag(page, "og:image")))
	}
	d.Category = guessCategory(d.Title)
	return d
}

func toDetails(v map[string]any) Details {
	loc := object(v["location"])
	addr, geo := object(loc["address"]), object(loc["geo"])
	d := Details{
		Title: clean(str(v["name"]), 255), Venue: clean(str(loc["name"]), 255),
		ImageURL: webURL(first(v["image"])), IsFree: offersFree(v["offers"]),
	}

	// Coordinates are the surest guide to the place, then the address.
	zone := time.UTC
	lat, ok1 := number(geo["latitude"])
	lng, ok2 := number(geo["longitude"])
	place, ok := Place{}, false
	if ok1 && ok2 {
		place, ok = NearestPlace(lat, lng)
	} else {
		place, ok = placeIn(str(addr["streetAddress"]), str(addr["addressLocality"]), str(loc["address"]), str(addr["addressRegion"]))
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

// placeIn finds a known place named in an address, trying the parts in
// order. Within one part an area beats its city: "Yaba, Lagos" is Yaba.
func placeIn(parts ...string) (Place, bool) {
	for _, part := range parts {
		var city *Place
		for i, p := range Places {
			if !words(regexp.QuoteMeta(p.Name)).MatchString(part) {
				continue
			}
			if p.Name != p.City.Name {
				return p, true
			}
			if city == nil {
				city = &Places[i]
			}
		}
		if city != nil {
			return *city, true
		}
	}
	return Place{}, false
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

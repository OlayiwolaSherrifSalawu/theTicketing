package domain

import (
	"context"
	"errors"
	"net/netip"
	"net/url"
	"slices"
	"strings"
)

const maxLinkLength = 2000

var (
	ErrBadLink        = errors.New("not a public https link")
	ErrNoAutomation   = errors.New("site does not allow automated reading")
	ErrTooManyLookups = errors.New("too many links looked up")
)

// PageDetails is what a page says about its event. Any field may be empty.
type PageDetails struct {
	Title, Venue, Place, Category, ImageURL string
	Date, Time, EndDate                     string // as form fields, in the place's timezone
	IsFree                                  *bool
}

// PageReader reads the page behind a cleaned link.
type PageReader interface {
	Read(ctx context.Context, link string) (PageDetails, error)
}

// closedSites turn automated visitors away, so their pages are never read;
// the member types the details instead.
var closedSites = []string{"x.com", "twitter.com", "t.co", "instagram.com", "facebook.com", "fb.com", "fb.me",
	"threads.net", "threads.com", "tiktok.com", "linkedin.com"}

// CheckReadable says whether a page may be read: ErrBadLink if the link
// isn't public, ErrNoAutomation if its site turns automated visitors away.
func CheckReadable(u *url.URL) error {
	if !isPublicLink(u) {
		return ErrBadLink
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if slices.ContainsFunc(closedSites, func(s string) bool { return host == s || strings.HasSuffix(host, "."+s) }) {
		return ErrNoAutomation
	}
	return nil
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
// Where that name leads can only be checked when connecting, which is up to
// the PageReader.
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
	return CleanText(strings.TrimPrefix(u.Hostname(), "www."), 50)
}

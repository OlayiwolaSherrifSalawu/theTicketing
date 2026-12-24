package discover

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"
)

func TestCleanLink(t *testing.T) {
	for in, want := range map[string]string{
		"https://luma.com/abc": "https://luma.com/abc",
		"  Luma.com/abc ":      "https://luma.com/abc",
		"http://example.com/e?id=7&utm_source=x&fbclid=1#top":     "https://example.com/e?id=7",
		"https://www.eventbrite.com:443/e/1?aff=ebdssbdestsearch": "https://www.eventbrite.com/e/1",
		"https://example.com./e":                                  "https://example.com/e",
	} {
		if got, err := CleanLink(in); err != nil || got != want {
			t.Errorf("CleanLink(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"", "party", "javascript:alert(1)", "ftp://example.com/x", "https://localhost/x",
		"https://127.0.0.1/", "https://169.254.169.254/latest/meta-data", "https://[::1]/", "https://example.com:8080/",
		"https://user:pass@example.com/", "file:///etc/passwd", "https://example.com/" + strings.Repeat("a", maxLinkLength)} {
		if got, err := CleanLink(in); err == nil {
			t.Errorf("CleanLink(%q) = %q; want an error", in, got)
		}
	}
}

func TestPublicAddresses(t *testing.T) {
	for _, s := range []string{"8.8.8.8", "104.18.2.3", "2606:4700::6810:1"} {
		if !isPublicAddr(netip.MustParseAddr(s)) {
			t.Errorf("%s should be allowed", s)
		}
	}
	for _, s := range []string{"127.0.0.1", "10.0.0.5", "172.16.0.1", "192.168.1.1", "169.254.169.254", "100.64.0.1",
		"0.0.0.0", "224.0.0.1", "255.255.255.255", "::", "::1", "fe80::1", "fd00::1", "::ffff:10.0.0.1",
		"64:ff9b::a00:1", "2002:a00:1::1"} {
		if isPublicAddr(netip.MustParseAddr(s)) {
			t.Errorf("%s should be refused", s)
		}
	}
	if publicOnly("tcp", "8.8.8.8:443", nil) != nil || publicOnly("tcp", "8.8.8.8:22", nil) == nil {
		t.Error("only port 443 should be allowed")
	}
}

// The real client must refuse a private address even when nothing before it
// did, which is what happens when a public name resolves to one.
func TestLinkReaderRefusesPrivateAddress(t *testing.T) {
	reached := false
	srv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }))
	defer srv.Close()
	_, err := NewLinkReader().Client.Get(srv.URL)
	if err == nil || !strings.Contains(err.Error(), "refusing to connect") || reached {
		t.Errorf("err = %v, reached = %v", err, reached)
	}
}

func TestCheckRedirect(t *testing.T) {
	for link, ok := range map[string]bool{
		"https://example.com/": true, "http://example.com/": false, "https://10.0.0.1/": false, "https://www.instagram.com/p/1": false,
	} {
		req := httptest.NewRequest(http.MethodGet, link, nil)
		if err := checkRedirect(req, nil); (err == nil) != ok {
			t.Errorf("redirect to %s: %v", link, err)
		}
	}
}

func TestLinkReaderLimits(t *testing.T) {
	asked := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		w.Write([]byte(`<meta property="og:title" content="Quiz">`))
	}))
	defer srv.Close()
	l := newLinkReader(srv.Client())
	ctx := context.Background()

	for _, link := range []string{"https://www.instagram.com/p/1", "https://x.com/a", "https://m.facebook.com/events/1"} {
		if _, err := l.Read(ctx, "ada", link); err == nil {
			t.Errorf("read %s", link)
		}
	}
	for range maxLookups {
		if d, err := l.Read(ctx, "ada", srv.URL); err != nil || d.Title != "Quiz" {
			t.Fatalf("Read = %+v, %v", d, err)
		}
	}
	if _, err := l.Read(ctx, "ada", srv.URL); !errors.Is(err, ErrTooManyLookups) {
		t.Errorf("err = %v, want the limit", err)
	}
	if _, err := l.Read(ctx, "bola", srv.URL); err != nil {
		t.Errorf("one member's limit affected another: %v", err)
	}
	if asked != maxLookups+1 {
		t.Errorf("site was asked %d times", asked)
	}
	if !l.allow("ada", time.Now().Add(lookupWindow+time.Minute)) {
		t.Error("the limit should wear off")
	}
}

func TestParseDetails(t *testing.T) {
	event := func(rest string) string {
		return `<script type="application/ld+json">{"@type":"Event","name":"Gospel &amp; Praise",` + rest + `}</script>`
	}
	cases := []struct {
		name, page string
		want       Details
	}{
		{"coordinates and a UTC time", event(`"startDate":"2026-12-30T23:30:00Z","endDate":"2026-12-31T03:00:00Z",
			"location":{"name":"Hall","geo":{"latitude":6.51,"longitude":3.37}}`),
			Details{Title: "Gospel & Praise", Venue: "Hall", Place: "Yaba", Category: "Gospel", Date: "2026-12-31", Time: "00:30"}},
		{"area in the address", event(`"startDate":"2026-12-30","endDate":"2027-01-02",
			"location":{"address":{"streetAddress":"5 Admiralty Way, Lekki, Lagos","addressLocality":"Lagos","addressCountry":"NG"}}`),
			Details{Title: "Gospel & Praise", Place: "Lekki", Category: "Gospel", Date: "2026-12-30", EndDate: "2027-01-02"}},
		{"address as text", event(`"location":{"address":"Civic Centre, Ibadan, Nigeria"}`),
			Details{Title: "Gospel & Praise", Place: "Ibadan", Category: "Gospel"}},
		{"same name in another country", event(`"location":{"address":{"addressLocality":"Maryland","addressCountry":"US"}}`),
			Details{Title: "Gospel & Praise", Category: "Gospel"}},
		{"preview tags only", `<meta content='Ada&#39;s Film Night' property='og:title'><meta property="og:image" content="https://i.test/a.jpg?x=1&amp;y=2">`,
			Details{Title: "Ada's Film Night", Category: "Movies", ImageURL: "https://i.test/a.jpg?x=1&y=2"}},
		{"nothing useful", `<html>hello</html>`, Details{}},
	}
	for _, c := range cases {
		if got := parseDetails([]byte(c.page)); got != c.want {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}
}

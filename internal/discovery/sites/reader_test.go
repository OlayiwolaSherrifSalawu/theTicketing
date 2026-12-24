package sites

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"

	discovery "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/discovery/domain"
)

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

func TestLinkReaderRead(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/quiz" {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(`<meta property="og:title" content="Quiz">`))
	}))
	defer srv.Close()
	l := newLinkReader(srv.Client())
	if d, err := l.Read(context.Background(), srv.URL+"/quiz"); err != nil || d.Title != "Quiz" {
		t.Errorf("Read = %+v, %v", d, err)
	}
	if _, err := l.Read(context.Background(), srv.URL+"/gone"); err == nil {
		t.Error("want an error for a missing page")
	}
}

func TestParseDetails(t *testing.T) {
	event := func(rest string) string {
		return `<script type="application/ld+json">{"@type":"Event","name":"Gospel &amp; Praise",` + rest + `}</script>`
	}
	cases := []struct {
		name, page string
		want       discovery.PageDetails
	}{
		{"coordinates and a UTC time", event(`"startDate":"2026-12-30T23:30:00Z","endDate":"2026-12-31T03:00:00Z",
			"location":{"name":"Hall","geo":{"latitude":6.51,"longitude":3.37}}`),
			discovery.PageDetails{Title: "Gospel & Praise", Venue: "Hall", Place: "Yaba", Category: "Gospel", Date: "2026-12-31", Time: "00:30"}},
		{"area in the address", event(`"startDate":"2026-12-30","endDate":"2027-01-02",
			"location":{"address":{"streetAddress":"5 Admiralty Way, Lekki, Lagos","addressLocality":"Lagos","addressCountry":"NG"}}`),
			discovery.PageDetails{Title: "Gospel & Praise", Place: "Lekki", Category: "Gospel", Date: "2026-12-30", EndDate: "2027-01-02"}},
		{"address as text", event(`"location":{"address":"Civic Centre, Ibadan, Nigeria"}`),
			discovery.PageDetails{Title: "Gospel & Praise", Place: "Ibadan", Category: "Gospel"}},
		{"same name in another country", event(`"location":{"address":{"addressLocality":"Maryland","addressCountry":"US"}}`),
			discovery.PageDetails{Title: "Gospel & Praise", Category: "Gospel"}},
		{"preview tags only", `<meta content='Ada&#39;s Film Night' property='og:title'><meta property="og:image" content="https://i.test/a.jpg?x=1&amp;y=2">`,
			discovery.PageDetails{Title: "Ada's Film Night", Category: "Movies", ImageURL: "https://i.test/a.jpg?x=1&y=2"}},
		{"nothing useful", `<html>hello</html>`, discovery.PageDetails{}},
	}
	for _, c := range cases {
		if got := parseDetails([]byte(c.page)); got != c.want {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}
}

package discover

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Shaped like the listing pages: an ItemList, string coordinates, dates
// with and without a time, and entries that must be skipped.
const page = `<html><script type="application/ld+json">{"@type":"ItemList","itemListElement":[
{"item":{"@type":"Event","name":"Jazz &amp; Wine","startDate":"2026-12-30","endDate":"2026-12-30","url":"https://x.test/jazz","image":"https://img.test/1.jpg",
 "location":{"name":"Hall","address":{"addressCountry":"NG","streetAddress":"1 Herbert Macaulay","addressLocality":"Yaba"},"geo":{"latitude":"6.51","longitude":"3.37"}}}},
{"item":{"@type":"MusicEvent","name":"Late Show","startDate":"2026-12-30T20:00:00.000+01:00","url":"https://x.test/late","image":["https://img.test/2.jpg"],
 "offers":[{"price":0},{"price":"5000"}],
 "location":{"name":"Club","address":{"addressCountry":"NG"},"geo":{"latitude":6.43,"longitude":3.42}}}},
{"item":{"@type":"Event","name":"Online thing","startDate":"2026-12-30","url":"https://x.test/online"}},
{"item":{"@type":"Event","name":"Bad link","startDate":"2026-12-30","url":"javascript:alert(1)",
 "location":{"address":{"addressCountry":"NG"},"geo":{"latitude":6.5,"longitude":3.4}}}},
{"item":{"@type":"Event","name":"Elsewhere","startDate":"2026-12-30","url":"https://x.test/uk",
 "location":{"address":{"addressCountry":"GB"},"geo":{"latitude":51.5,"longitude":-0.1}}}}
]}</script><script type="application/ld+json">{broken</script></html>`

func TestParse(t *testing.T) {
	events := parse([]byte(page), "Test", lagos)
	if len(events) != 2 {
		t.Fatalf("got %d events, want 2: %+v", len(events), events)
	}
	jazz, late := events[0], events[1]
	if jazz.Title != "Jazz & Wine" || jazz.HasTime || jazz.IsFree != nil || jazz.Address != "1 Herbert Macaulay, Yaba" {
		t.Errorf("jazz = %+v", jazz)
	}
	// A date-only event runs until midnight Lagos time.
	if want := time.Date(2026, 12, 30, 23, 0, 0, 0, time.UTC); !jazz.EndsAt.Equal(want) {
		t.Errorf("jazz ends %v, want %v", jazz.EndsAt.UTC(), want)
	}
	if !late.HasTime || late.IsFree == nil || *late.IsFree || late.ImageURL != "https://img.test/2.jpg" {
		t.Errorf("late = %+v", late)
	}
}

func TestCityMergesListings(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "free--"):
			http.Error(w, "slow down", http.StatusTooManyRequests)
		case strings.Contains(r.URL.Path, "paid--"):
			t.Error("kept asking a source that refused")
		case strings.HasSuffix(r.URL.Path, "/events/"):
			w.Write([]byte(page))
		}
	}))
	defer srv.Close()
	f := &Fetcher{Client: srv.Client(), Eventbrite: srv.URL, Luma: srv.URL}
	events, err := f.City(context.Background(), lagos)
	if len(events) != 2 || err == nil {
		t.Fatalf("City = %d events, %v; want the 2 that were read plus the refusal", len(events), err)
	}

	srv.Close()
	if _, err := f.City(context.Background(), lagos); err == nil {
		t.Error("want an error when every page fails")
	}
}

func TestCityLearnsPriceFromListing(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, "paid--") {
			w.Write([]byte(page))
		}
	}))
	defer srv.Close()
	f := &Fetcher{Client: srv.Client(), Eventbrite: srv.URL, Luma: srv.URL}
	events, err := f.City(context.Background(), lagos)
	if err != nil || len(events) != 2 {
		t.Fatalf("City = %d events, %v; want 2 with no duplicates", len(events), err)
	}
	if e := events[0]; e.IsFree == nil || !*e.IsFree {
		t.Errorf("price should come from the free listing: %+v", e)
	}
	if e := events[1]; *e.IsFree {
		t.Errorf("the event's own price must win over the listing's: %+v", e)
	}
}

func TestPlaces(t *testing.T) {
	yaba, ok := FindPlace(" yaba, Lagos")
	if !ok || yaba.City != lagos {
		t.Fatalf("FindPlace = %+v, %v", yaba, ok)
	}
	if p, ok := NearestPlace(6.51, 3.37); !ok || p.Name != "Yaba" {
		t.Errorf("NearestPlace = %v, %v", p.Name, ok)
	}
	if p, ok := NearestPlace(51.5, -0.1); ok {
		t.Errorf("London matched %v", p.Name)
	}
	if km := DistanceKm(6.5095, 3.3711, 6.4281, 3.4219); km < 10 || km > 11.5 {
		t.Errorf("Yaba to Victoria Island = %.1f km", km)
	}
}

func TestPlacesAreConsistent(t *testing.T) {
	seen := map[string]bool{}
	for _, p := range Places {
		name := strings.ToLower(p.Name)
		if seen[name] {
			t.Errorf("%s is listed twice", p.Name)
		}
		seen[name] = true
		city, ok := FindPlace(p.City.Name)
		if !ok {
			t.Errorf("%s: its city %s can't be searched", p.Name, p.City.Name)
		} else if km := DistanceKm(p.Lat, p.Lng, city.Lat, city.Lng); km > 80 {
			t.Errorf("%s is %.0f km from %s; check its coordinates", p.Name, km, city.Name)
		}
	}
}

func TestGuessCategory(t *testing.T) {
	for title, want := range map[string]string{
		"Gospel Concert Live": "Gospel", "Lagos Tech Fest": "Tech", "Comedy Night": "Shows",
		"Partying": "", "Movie Premiere": "Movies",
	} {
		if got := guessCategory(title); got != want {
			t.Errorf("guessCategory(%q) = %q, want %q", title, got, want)
		}
	}
}

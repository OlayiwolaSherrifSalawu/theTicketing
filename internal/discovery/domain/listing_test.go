package domain

import (
	"strings"
	"testing"
	"time"
)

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
		if got := GuessCategory(title); got != want {
			t.Errorf("GuessCategory(%q) = %q, want %q", title, got, want)
		}
	}
}

func TestWindow(t *testing.T) {
	lagos := time.FixedZone("WAT", 3600)
	at := func(d, h int) time.Time { return time.Date(2026, 12, d, h, 0, 0, 0, lagos) }
	for _, c := range []struct {
		when          string
		now, from, to time.Time
	}{
		{"today", at(24, 10), at(24, 10), at(25, 0)},
		{"weekend", at(24, 10), at(25, 17), at(28, 0)}, // Thursday
		{"weekend", at(27, 10), at(27, 10), at(28, 0)}, // Sunday
		{"weekend", at(21, 10), at(25, 17), at(28, 0)}, // Monday
		{"", at(24, 10), time.Time{}, time.Time{}},
	} {
		if from, to := Window(c.when, c.now); !from.Equal(c.from) || !to.Equal(c.to) {
			t.Errorf("%s at %v = %v to %v", c.when, c.now, from, to)
		}
	}
}

package domain

import (
	"errors"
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

func TestSubmissionEvent(t *testing.T) {
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	good := Submission{URL: "https://example.com/e", Title: "Jazz", Place: "Yaba", Date: "2026-12-30", Time: "19:00", Category: "Music", Price: "free",
		ImageURL: "javascript:alert(1)"}
	e, err := good.Event(now)
	if err != nil {
		t.Fatal(err)
	}
	// 19:00 in Lagos is 18:00 UTC.
	if want := time.Date(2026, 12, 30, 18, 0, 0, 0, time.UTC); !e.StartsAt.Equal(want) || !e.HasTime {
		t.Errorf("starts %v, want %v", e.StartsAt.UTC(), want)
	}
	if e.City != "lagos" || e.Address != "Yaba, Lagos" || e.Source != "example.com" || e.IsFree == nil || !*e.IsFree || e.ImageURL != "" {
		t.Errorf("event = %+v", e)
	}

	today := good
	today.Date, today.Time = "2026-12-24", ""
	if _, err := today.Event(now); err != nil {
		t.Errorf("an event today with no time is still on: %v", err)
	}
	for field, change := range map[string]func(*Submission){
		"url":      func(v *Submission) { v.URL = "https://10.0.0.1/" },
		"title":    func(v *Submission) { v.Title = "" },
		"place":    func(v *Submission) { v.Place = "Atlantis" },
		"date":     func(v *Submission) { v.Date = "2026-12-20" },
		"time":     func(v *Submission) { v.Time = "7pm" },
		"endDate":  func(v *Submission) { v.EndDate = "2026-12-29" },
		"category": func(v *Submission) { v.Category = "Nope" },
	} {
		v := good
		change(&v)
		var invalid *InvalidError
		if _, err := v.Event(now); !errors.As(err, &invalid) || invalid.Field != field {
			t.Errorf("%s: got %v", field, err)
		}
	}
}

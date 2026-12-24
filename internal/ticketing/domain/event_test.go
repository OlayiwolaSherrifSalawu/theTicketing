package domain

import (
	"errors"
	"testing"
	"time"
)

func TestNewEvent(t *testing.T) {
	now := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	valid := func() Details {
		return Details{EventName: "Gig", Location: "Lagos", StartTime: now.Add(time.Hour), TotalCapacity: 100}
	}
	five, tooMany := 5, 101

	e, err := NewEvent(valid(), now)
	if err != nil {
		t.Fatal(err)
	}
	if e.AvailableTickets != 100 || e.Category != "Music" || e.TicketsTypes != "FREE" {
		t.Errorf("defaults not applied: %+v", e)
	}

	d := valid()
	d.AvailableTickets, d.Category, d.PriceCents = &five, "tech", 2500
	if e, err = NewEvent(d, now); err != nil || e.AvailableTickets != 5 || e.Category != "Tech" || e.TicketsTypes != "General Admission" {
		t.Errorf("NewEvent = %+v, %v", e, err)
	}

	bad := map[string]func(*Details){
		"eventName":        func(d *Details) { d.EventName = "  " },
		"location":         func(d *Details) { d.Location = "" },
		"date":             func(d *Details) { d.StartTime = now.Add(-time.Hour) },
		"totalCapacity":    func(d *Details) { d.TotalCapacity = 0 },
		"availableTickets": func(d *Details) { d.AvailableTickets = &tooMany },
		"priceCents":       func(d *Details) { d.PriceCents = -1 },
		"category":         func(d *Details) { d.Category = "Knitting" },
		"imageUrl":         func(d *Details) { d.ImageURL = "javascript:alert(1)" },
		"streamUrl":        func(d *Details) { d.StreamURL = "javascript:alert(1)" },
		"visibility":       func(d *Details) { d.Visibility = "secret" },
	}
	for field, mutate := range bad {
		d := valid()
		mutate(&d)
		var invalid *InvalidError
		if _, err := NewEvent(d, now); !errors.As(err, &invalid) || invalid.Field != field {
			t.Errorf("%s: got %v, want error on that field", field, err)
		}
	}
}

func TestOpenTo(t *testing.T) {
	host := "host"
	private := &Event{Visibility: Private, OrganizerId: &host, InviteToken: "secret"}
	for _, c := range []struct {
		who  string
		v    Viewer
		want bool
	}{
		{"guest", Viewer{}, false},
		{"stranger", Viewer{UserID: "other"}, false},
		{"wrong link", Viewer{UserID: "other", Invite: "nope"}, false},
		{"guest with link", Viewer{Invite: "secret"}, true},
		{"organizer", Viewer{UserID: "host"}, true},
	} {
		if got := private.OpenTo(c.v); got != c.want {
			t.Errorf("private event, %s: %v, want %v", c.who, got, c.want)
		}
	}
	// Imported events have no organizer or token, and empty must not match empty.
	if (&Event{Visibility: Private}).OpenTo(Viewer{}) {
		t.Error("a guest got into a private event with no organizer")
	}
	if !(&Event{Visibility: Public}).OpenTo(Viewer{}) {
		t.Error("public events are open to everyone")
	}
}

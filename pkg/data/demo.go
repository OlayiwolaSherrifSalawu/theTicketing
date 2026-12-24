package data

import (
	"context"
	"errors"
	"time"

	accounts "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/accounts/domain"
	"github.com/OlayiwolaSherrifSalawu/theTicketing.git/pkg/model"
	"github.com/OlayiwolaSherrifSalawu/theTicketing.git/pkg/model/theticket"
	"github.com/google/uuid"
)

// DemoOrganizerEmail owns the sample events on a demo deployment. The
// .invalid domain can never receive mail, and the account's password is
// locked, so nobody can log in as it.
const DemoOrganizerEmail = "demo-organizer@theticketing.invalid"

const demoOrganizerName = "theticketing-demo"

// demoZone is West Africa Time, where the sample events take place.
var demoZone = time.FixedZone("WAT", 60*60)

type demoEvent struct {
	name, category, location, ticketType, description string
	inDays, hour, capacity, priceCents                int
}

var demoEvents = []demoEvent{
	{"Go Meetup: Server-Rendered Apps with htmx", "Tech", "Yaba, Lagos", "Free RSVP",
		"An evening of short talks on building web apps in Go with html/template and htmx, followed by open Q&A.\n\nBring a laptop if you want to follow along with the live coding.",
		6, 18, 80, 0},
	{"Lagos Jazz Night", "Music", "Victoria Island, Lagos", "General Admission",
		"Live jazz from three local bands across two stages.\n\nDoors open an hour before the first set. Food and drinks are available inside.",
		9, 19, 200, 2500},
	{"Open Studio: Contemporary Painting", "Arts", "Ikoyi, Lagos", "Day Pass",
		"Walk through working studios, meet the painters and see pieces in progress.\n\nGuided tours start every hour.",
		13, 11, 60, 1000},
	{"Five-a-Side Football Tournament", "Sports", "Surulere, Lagos", "Spectator",
		"Sixteen community teams, one day, knockout format. Spectator tickets cover the whole day.",
		16, 9, 120, 500},
	{"Street Food Festival", "Food", "Lekki, Lagos", "Day Pass",
		"Over thirty vendors serving dishes from across West Africa, with cooking demos through the afternoon.",
		20, 12, 500, 1500},
	{"Afrobeats Live", "Music", "Wuse II, Abuja", "General Admission",
		"A full evening of Afrobeats with a live band and two DJ sets.",
		27, 20, 300, 3000},
	{"Product Design Workshop", "Tech", "Wuse II, Abuja", "Workshop Seat",
		"A hands-on day on user research, wireframing and usability testing, run in small groups.\n\nLunch is included.",
		34, 10, 40, 4000},
}

// SeedDemo keeps a demo deployment stocked with events to browse and book.
// It creates the demo organizer the first time, then publishes each sample
// event that doesn't already have an upcoming copy, dated relative to now.
// Calling it on every start is safe, and it tops the set back up as old
// sample events pass. It returns how many events it published.
func SeedDemo(ctx context.Context, users accounts.Users, store *theticket.TheTicketModel, now time.Time) (int, error) {
	organizer, err := demoOrganizer(ctx, users, now)
	if err != nil {
		return 0, err
	}
	existing, err := store.GetEventsByOrganizer(ctx, organizer.ID)
	if err != nil {
		return 0, err
	}
	upcoming := map[string]bool{}
	for _, e := range existing {
		if e.StartTime.After(now) {
			upcoming[e.EventName] = true
		}
	}

	today := now.In(demoZone)
	published := 0
	for _, d := range demoEvents {
		if upcoming[d.name] {
			continue
		}
		e := &model.Event{
			EventName:        d.name,
			Category:         d.category,
			Location:         d.location,
			TicketsTypes:     d.ticketType,
			Description:      d.description,
			StartTime:        time.Date(today.Year(), today.Month(), today.Day()+d.inDays, d.hour, 0, 0, 0, demoZone),
			TotalCapacity:    d.capacity,
			AvailableTickets: d.capacity,
			PriceCents:       d.priceCents,
			OrganizerId:      &organizer.ID,
		}
		if err := store.InsertT(ctx, e); err != nil {
			return published, err
		}
		published++
	}
	return published, nil
}

func demoOrganizer(ctx context.Context, users accounts.Users, now time.Time) (*accounts.User, error) {
	u, err := users.ByEmail(ctx, DemoOrganizerEmail)
	if err == nil {
		return u, nil
	}
	if !errors.Is(err, accounts.ErrNotFound) {
		return nil, err
	}
	u = &accounts.User{
		ID:           uuid.NewString(),
		UserName:     demoOrganizerName,
		EmailAddress: DemoOrganizerEmail,
		CreatedAt:    now,
		PasswordHash: accounts.LockedPassword,
	}
	return u, users.Add(ctx, u)
}

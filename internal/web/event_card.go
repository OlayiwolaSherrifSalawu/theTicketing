package web

import (
	"cmp"
	"fmt"
	"time"

	ticketing "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/ticketing/domain"
	"github.com/OlayiwolaSherrifSalawu/theTicketing.git/web"
)

// fewLeft is when lists start saying how many tickets are left.
const fewLeft = 15

// EventCard is what lists of events show for each one.
type EventCard struct {
	ID          string
	URL         string // its page: ours, or the listing's on another site
	Source      string // the other site's name; empty for our own events
	Sample      bool
	Name        string
	Location    string
	StartTime   time.Time
	Description string
	Status      string // "Sold out", "7 left" or "Sample event"; empty when there are plenty
	SoldOut     bool
	Friends     string // "ada is going", for a visitor with friends
	Category    string
	PriceLabel  string
	ImageURL    string // the organizer's picture, or one for the category
	Poster      web.Poster
}

func buildEventCard(e *ticketing.Event) EventCard {
	status := ""
	switch {
	case e.Sample:
		status = "Sample event"
	case e.SoldOut():
		status = "Sold out"
	case e.AvailableTickets <= fewLeft:
		status = fmt.Sprintf("%d left", e.AvailableTickets)
	}

	return EventCard{
		ID:          e.Id,
		URL:         "/event/" + e.Id,
		Sample:      e.Sample,
		Name:        e.EventName,
		Location:    e.Location,
		StartTime:   e.StartTime,
		Description: e.Description,
		Status:      status,
		SoldOut:     e.SoldOut(),
		Category:    e.Category,
		PriceLabel:  web.Price(e.PriceCents),
		ImageURL:    cmp.Or(e.ImageURL, web.Photo(e.Category, e.Id)),
		Poster:      web.Poster{At: e.StartTime.UTC(), Local: true},
	}
}

// Day is the event's date where it takes place, or "" for one with a start
// time, which the page shows in the visitor's own timezone instead.
func (c EventCard) Day() string {
	if c.Poster.Local || c.Poster.At.IsZero() {
		return ""
	}
	return c.Poster.At.Format(time.DateOnly)
}

func buildEventCards(events []*ticketing.Event) []EventCard {
	cards := make([]EventCard, 0, len(events))
	for _, e := range events {
		cards = append(cards, buildEventCard(e))
	}
	return cards
}

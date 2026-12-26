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
	Name        string
	Location    string
	StartTime   time.Time
	Description string
	Status      string // "Sold out" or "7 left"; empty when there are plenty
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
	case e.SoldOut():
		status = "Sold out"
	case e.AvailableTickets <= fewLeft:
		status = fmt.Sprintf("%d left", e.AvailableTickets)
	}

	return EventCard{
		ID:          e.Id,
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

func buildEventCards(events []*ticketing.Event) []EventCard {
	cards := make([]EventCard, 0, len(events))
	for _, e := range events {
		cards = append(cards, buildEventCard(e))
	}
	return cards
}

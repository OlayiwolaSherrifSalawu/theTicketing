package web

import (
	"fmt"
	"time"

	ticketing "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/ticketing/domain"
	"github.com/OlayiwolaSherrifSalawu/theTicketing.git/web"
)

// EventCard is what the home page template renders for one event.
type EventCard struct {
	ID          string
	Name        string
	Location    string
	DateLabel   string
	StartTime   time.Time
	StatusLabel string
	StatusClass string // tailwind classes for the status pill
	Category    string
	PriceLabel  string
	ImageURL    string
	Poster      web.Poster // shown when there is no picture
}

func buildEventCard(e *ticketing.Event) EventCard {
	status, statusClass := "Available", "bg-emerald-50 text-emerald-700"
	switch {
	case e.SoldOut():
		status, statusClass = "Sold Out", "bg-ink-faint/20 text-ink-soft"
	case e.AvailableTickets <= 15:
		status, statusClass = fmt.Sprintf("%d left", e.AvailableTickets), "bg-amber-50 text-amber-700"
	}

	return EventCard{
		ID:          e.Id,
		Name:        e.EventName,
		Location:    e.Location,
		DateLabel:   e.StartTime.Format("Jan 2, 2006"),
		StartTime:   e.StartTime,
		StatusLabel: status,
		StatusClass: statusClass,
		Category:    e.Category,
		PriceLabel:  web.Price(e.PriceCents),
		ImageURL:    e.ImageURL, // empty: templates show the poster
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

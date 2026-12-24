package api

import (
	"net/url"
	"time"
)

// eventInput is the JSON body for creating or updating an event. JSON
// names match eventJSON so clients send the same shape they receive, and the
// fields match ticketing.Details so one converts to the other.
type eventInput struct {
	EventName        string    `json:"eventName"`
	Location         string    `json:"location"`
	StartTime        time.Time `json:"date"`
	TotalCapacity    int       `json:"totalCapacity"`
	AvailableTickets *int      `json:"availableTickets"`
	TicketsTypes     string    `json:"ticketsTypes"`
	Description      string    `json:"description"`
	Category         string    `json:"category"`
	PriceCents       int       `json:"priceCents"`
	ImageURL         string    `json:"imageUrl"`
	Visibility       string    `json:"visibility"`
	StreamURL        string    `json:"streamUrl"`
}

func isWebURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

package domain

import "errors"

var (
	ErrNotFound         = errors.New("event or ticket not found")
	ErrForbidden        = errors.New("not the organizer of this event")
	ErrBadQuantity      = errors.New("number of tickets is out of range")
	ErrSoldOut          = errors.New("not enough tickets available")
	ErrEventStarted     = errors.New("event has already started")
	ErrSample           = errors.New("sample events can't be booked")
	ErrCapacityTooLow   = errors.New("capacity is lower than tickets already sold")
	ErrAlreadyCancelled = errors.New("ticket is already cancelled")
)

// InvalidError says which part of an event's details is wrong, in words that
// can be shown to the organizer.
type InvalidError struct {
	Field   string
	Message string
}

func (e *InvalidError) Error() string { return e.Message }

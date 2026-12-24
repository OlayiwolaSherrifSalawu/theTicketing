package theticket

import (
	"database/sql"
	"errors"
)

// Sentinel errors the HTTP layer maps onto status codes. Queries return
// these (wrapped or bare) instead of raw driver errors whenever the cause
// is the caller's fault rather than the database's.
var (
	ErrNotFound         = errors.New("record not found")
	ErrForbidden        = errors.New("not the owner of this record")
	ErrSoldOut          = errors.New("not enough tickets available")
	ErrEventStarted     = errors.New("event has already started")
	ErrCapacityTooLow   = errors.New("capacity is lower than tickets already sold")
	ErrAlreadyCancelled = errors.New("ticket is already cancelled")
)

// translate maps driver-level errors onto the sentinels above. Anything it
// doesn't recognise is returned unchanged.
func translate(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

package postgres

import (
	"context"
	"database/sql"

	ticketing "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/ticketing/domain"
)

// RemoveMember deletes a member's bookings and the events they organize,
// inside the transaction that deletes their account. Seats they held at
// events that haven't started go back on sale. Other people's bookings for
// the deleted events go too, as when an organizer deletes one event.
func RemoveMember(ctx context.Context, tx *sql.Tx, userID string) error {
	_, err := tx.ExecContext(ctx, `
		WITH gone AS (
			DELETE FROM tickets WHERE user_id = $1 RETURNING event_id, quantity, status
		), freed AS (
			SELECT event_id, sum(quantity) AS seats FROM gone WHERE status = $2 GROUP BY event_id
		)
		UPDATE events e SET available_tickets = e.available_tickets + freed.seats
		FROM freed WHERE e.id = freed.event_id AND e.start_time > now()`, userID, ticketing.Confirmed)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "DELETE FROM events WHERE organizer_id = $1", userID)
	return err
}

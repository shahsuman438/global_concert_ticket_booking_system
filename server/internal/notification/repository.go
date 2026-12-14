package notification

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

type repository struct {
	pool *pgxpool.Pool
}

// NewRepository reads tickets from PostgreSQL.
func NewRepository(pool *pgxpool.Pool) Tickets {
	return &repository{pool: pool}
}

func (r *repository) Ticket(ctx context.Context, bookingID string) (Ticket, error) {
	var id pgtype.UUID
	if err := id.Scan(bookingID); err != nil {
		return Ticket{}, ErrBookingNotFound
	}

	t := Ticket{BookingID: bookingID}
	err := r.pool.QueryRow(ctx, `
		SELECT COALESCE(b.customer_email, ''), e.name, e.venue, e.starts_at, b.total_price_cents
		FROM bookings b
		JOIN events e ON e.id = b.event_id
		WHERE b.id = $1`, id,
	).Scan(&t.Email, &t.EventName, &t.Venue, &t.StartsAt, &t.TotalPriceCents)
	if errors.Is(err, pgx.ErrNoRows) {
		return Ticket{}, ErrBookingNotFound
	}
	if err != nil {
		return Ticket{}, fmt.Errorf("load booking: %w", err)
	}

	rows, err := r.pool.Query(ctx, `
		SELECT inv.display_name, bi.quantity, bi.unit_price_cents
		FROM booking_items bi
		JOIN ticket_inventory inv ON inv.event_id = bi.event_id AND inv.tier = bi.tier
		WHERE bi.booking_id = $1
		ORDER BY bi.unit_price_cents DESC, bi.tier`, id)
	if err != nil {
		return Ticket{}, fmt.Errorf("load booking items: %w", err)
	}
	t.Lines, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Line])
	if err != nil {
		return Ticket{}, fmt.Errorf("load booking items: %w", err)
	}
	return t, nil
}

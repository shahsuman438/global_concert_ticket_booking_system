// Package store contains PostgreSQL data access.
package store

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"concert-booking/server/internal/booking"
)

type Store struct {
	pool *pgxpool.Pool
}

func New(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

type Tier struct {
	Tier              string `json:"tier"`
	DisplayName       string `json:"displayName"`
	PriceCents        int    `json:"priceCents"`
	TotalQuantity     int    `json:"totalQuantity"`
	AvailableQuantity int    `json:"availableQuantity"`
}

type Event struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Venue    string    `json:"venue"`
	StartsAt time.Time `json:"startsAt"`
	Tiers    []Tier    `json:"tiers"`
}

// ListEvents returns all events with their tier inventory, ordered by start time
// and tier price (highest first). Quantities are a point-in-time snapshot.
func (s *Store) ListEvents(ctx context.Context) ([]Event, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT e.id::text, e.name, e.venue, e.starts_at,
		       i.tier, i.price_cents, i.total_quantity, i.available_quantity
		FROM events e
		JOIN ticket_inventory i ON i.event_id = e.id
		ORDER BY e.starts_at, e.id, i.price_cents DESC`)
	if err != nil {
		return nil, fmt.Errorf("query events: %w", err)
	}
	defer rows.Close()

	events := []Event{}
	for rows.Next() {
		var e Event
		var t Tier
		if err := rows.Scan(&e.ID, &e.Name, &e.Venue, &e.StartsAt,
			&t.Tier, &t.PriceCents, &t.TotalQuantity, &t.AvailableQuantity); err != nil {
			return nil, fmt.Errorf("scan event: %w", err)
		}
		t.DisplayName = booking.DisplayName(t.Tier)

		if n := len(events); n > 0 && events[n-1].ID == e.ID {
			events[n-1].Tiers = append(events[n-1].Tiers, t)
			continue
		}
		e.Tiers = []Tier{t}
		events = append(events, e)
	}
	return events, rows.Err()
}

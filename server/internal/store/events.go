// Package store contains PostgreSQL data access.
package store

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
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

// EventSummary is one entry of the event list.
type EventSummary struct {
	Event
	// MinPriceCents is 0 for an event with no tickets on sale.
	MinPriceCents int    `json:"minPriceCents"`
	Availability  string `json:"availability"`
}

const (
	AvailabilityAvailable = "available"
	AvailabilityFewLeft   = "few_left"
	AvailabilitySoldOut   = "sold_out"
)

// EventPosition is an event's place in the list order.
type EventPosition struct {
	StartsAt time.Time
	ID       string
}

// EventFilter selects a page of future events. Zero values mean no filter.
type EventFilter struct {
	// Query is a case-insensitive substring of the event name.
	Query       string
	StartsFrom  *time.Time // inclusive
	StartsUntil *time.Time // exclusive
	After       *EventPosition
	Limit       int
}

// likeEscaper makes LIKE treat its wildcards literally.
var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// listEventsSQL builds the list query from only the filters in use, so that
// PostgreSQL can pick an index for each. The page of events is chosen first and
// inventory is read for those events alone.
func listEventsSQL(f EventFilter) (string, []any) {
	var args []any
	arg := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	}

	where := []string{"starts_at > now()"}
	if f.Query != "" {
		where = append(where, "lower(name) LIKE lower("+arg("%"+likeEscaper.Replace(f.Query)+"%")+`) ESCAPE '\'`)
	}
	if f.StartsFrom != nil {
		where = append(where, "starts_at >= "+arg(*f.StartsFrom))
	}
	if f.StartsUntil != nil {
		where = append(where, "starts_at < "+arg(*f.StartsUntil))
	}
	if f.After != nil {
		where = append(where, "(starts_at, id) > ("+arg(f.After.StartsAt)+", "+arg(f.After.ID)+"::uuid)")
	}

	// One extra event tells whether there is a next page.
	page := "SELECT id, name, venue, starts_at FROM events WHERE " + strings.Join(where, " AND ") +
		" ORDER BY starts_at, id LIMIT " + arg(f.Limit+1)

	return `SELECT e.id::text, e.name, e.venue, e.starts_at,
	       i.tier, i.price_cents, i.total_quantity, i.available_quantity
	FROM (` + page + `) e
	LEFT JOIN ticket_inventory i ON i.event_id = e.id
	ORDER BY e.starts_at, e.id, i.price_cents DESC`, args
}

// ListEvents returns up to f.Limit future events ordered by (start time, ID),
// and whether more follow. Quantities are a point-in-time snapshot.
func (s *Store) ListEvents(ctx context.Context, f EventFilter) ([]EventSummary, bool, error) {
	sql, args := listEventsSQL(f)
	rows, err := s.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, false, fmt.Errorf("query events: %w", err)
	}
	events, err := scanEvents(rows)
	if err != nil {
		return nil, false, err
	}

	more := len(events) > f.Limit
	if more {
		events = events[:f.Limit]
	}
	summaries := make([]EventSummary, len(events))
	for i, e := range events {
		summaries[i] = summarize(e)
	}
	return summaries, more, nil
}

// GetEvent returns one event with its tiers, including an event that has
// already started. An unknown ID is booking.ErrEventNotFound.
func (s *Store) GetEvent(ctx context.Context, id string) (Event, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT e.id::text, e.name, e.venue, e.starts_at,
		       i.tier, i.price_cents, i.total_quantity, i.available_quantity
		FROM events e
		LEFT JOIN ticket_inventory i ON i.event_id = e.id
		WHERE e.id = $1
		ORDER BY i.price_cents DESC`, id)
	if err != nil {
		return Event{}, fmt.Errorf("query event: %w", err)
	}
	events, err := scanEvents(rows)
	if err != nil {
		return Event{}, err
	}
	if len(events) == 0 {
		return Event{}, booking.ErrEventNotFound
	}
	return events[0], nil
}

// scanEvents groups joined event/tier rows, which must be ordered by event.
// The tier columns are NULL for an event without inventory.
func scanEvents(rows pgx.Rows) ([]Event, error) {
	defer rows.Close()

	events := []Event{}
	for rows.Next() {
		var e Event
		var tier *string
		var price, total, available *int
		if err := rows.Scan(&e.ID, &e.Name, &e.Venue, &e.StartsAt, &tier, &price, &total, &available); err != nil {
			return nil, fmt.Errorf("scan event: %w", err)
		}
		if n := len(events); n == 0 || events[n-1].ID != e.ID {
			e.Tiers = []Tier{}
			events = append(events, e)
		}
		if tier == nil {
			continue
		}
		last := &events[len(events)-1]
		last.Tiers = append(last.Tiers, Tier{
			Tier:              *tier,
			DisplayName:       booking.DisplayName(*tier),
			PriceCents:        *price,
			TotalQuantity:     *total,
			AvailableQuantity: *available,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read events: %w", err)
	}
	return events, nil
}

// summarize derives the list fields from an event's tiers. "Few left" means
// 10% or less of all its seats remain.
func summarize(e Event) EventSummary {
	s := EventSummary{Event: e, Availability: AvailabilityAvailable}
	total, available := 0, 0
	for _, t := range e.Tiers {
		total += t.TotalQuantity
		available += t.AvailableQuantity
		if s.MinPriceCents == 0 || t.PriceCents < s.MinPriceCents {
			s.MinPriceCents = t.PriceCents
		}
	}
	switch {
	case available == 0:
		s.Availability = AvailabilitySoldOut
	case available*10 <= total:
		s.Availability = AvailabilityFewLeft
	}
	return s
}

package event

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type repository struct {
	pool *pgxpool.Pool
}

// NewRepository reads the catalog from PostgreSQL.
func NewRepository(pool *pgxpool.Pool) Repository {
	return &repository{pool: pool}
}

// likeEscaper makes LIKE treat its wildcards literally.
var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// listEventsSQL builds the list query from only the filters in use, so that
// PostgreSQL can pick an index for each. The page of events is chosen first and
// inventory is read for those events alone.
func listEventsSQL(f Filter) (string, []any) {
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

func (r *repository) ListEvents(ctx context.Context, f Filter) ([]Event, error) {
	sql, args := listEventsSQL(f)
	rows, err := r.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, fmt.Errorf("query events: %w", err)
	}
	return scanEvents(rows)
}

func (r *repository) GetEvent(ctx context.Context, id string) (Event, error) {
	rows, err := r.pool.Query(ctx, `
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
		return Event{}, ErrNotFound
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
		var code *string
		var price, total, available *int
		if err := rows.Scan(&e.ID, &e.Name, &e.Venue, &e.StartsAt, &code, &price, &total, &available); err != nil {
			return nil, fmt.Errorf("scan event: %w", err)
		}
		if n := len(events); n == 0 || events[n-1].ID != e.ID {
			e.Tiers = []Tier{}
			events = append(events, e)
		}
		if code == nil {
			continue
		}
		last := &events[len(events)-1]
		last.Tiers = append(last.Tiers, Tier{
			Tier:              *code,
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

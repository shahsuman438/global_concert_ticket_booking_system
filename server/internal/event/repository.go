package event

import (
	"context"
	"errors"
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
	       i.tier, i.display_name, i.price_cents, i.total_quantity, i.available_quantity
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
		       i.tier, i.display_name, i.price_cents, i.total_quantity, i.available_quantity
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
		var code, name *string
		var price, total, available *int
		if err := rows.Scan(&e.ID, &e.Name, &e.Venue, &e.StartsAt, &code, &name, &price, &total, &available); err != nil {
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
			DisplayName:       *name,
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

// ─── Administration ──────────────────────────────────────────────────────────

type adminRepository struct {
	pool *pgxpool.Pool
}

// NewAdminRepository stores events and reads their sales from PostgreSQL.
func NewAdminRepository(pool *pgxpool.Pool) AdminRepository {
	return &adminRepository{pool: pool}
}

func (r *adminRepository) InsertEvent(ctx context.Context, e NewEvent) (bool, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return false, fmt.Errorf("begin create event: %w", err)
	}
	defer tx.Rollback(context.Background()) //nolint:errcheck

	tag, err := tx.Exec(ctx, `
		INSERT INTO events (id, name, venue, starts_at, time_zone)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (id) DO NOTHING`,
		e.ID, e.Name, e.Venue, e.StartsAt, e.TimeZone)
	if err != nil {
		return false, fmt.Errorf("insert event: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return false, nil
	}
	for _, c := range e.Categories {
		if _, err := tx.Exec(ctx, `
			INSERT INTO ticket_inventory (event_id, tier, display_name, price_cents, total_quantity, available_quantity)
			VALUES ($1, $2, $3, $4, $5, $5)`,
			e.ID, c.Code, c.Name, c.PriceCents, c.Quantity); err != nil {
			return false, fmt.Errorf("insert category: %w", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return false, fmt.Errorf("commit create event: %w", err)
	}
	return true, nil
}

func (r *adminRepository) StoredEvent(ctx context.Context, id string) (NewEvent, error) {
	e := NewEvent{ID: id}
	err := r.pool.QueryRow(ctx, `
		SELECT name, venue, starts_at, time_zone FROM events WHERE id = $1`, id,
	).Scan(&e.Name, &e.Venue, &e.StartsAt, &e.TimeZone)
	if errors.Is(err, pgx.ErrNoRows) {
		return NewEvent{}, ErrNotFound
	}
	if err != nil {
		return NewEvent{}, fmt.Errorf("load event: %w", err)
	}
	rows, err := r.pool.Query(ctx, `
		SELECT tier, display_name, total_quantity, price_cents
		FROM ticket_inventory WHERE event_id = $1`, id)
	if err != nil {
		return NewEvent{}, fmt.Errorf("load categories: %w", err)
	}
	e.Categories, err = pgx.CollectRows(rows, pgx.RowToStructByPos[NewCategory])
	if err != nil {
		return NewEvent{}, fmt.Errorf("load categories: %w", err)
	}
	return e, nil
}

// adminEventColumns reads an event and its figures. Each subquery covers one
// event, through the inventory primary key and bookings_event_created_idx.
const adminEventColumns = `
	e.id::text, e.name, e.venue, e.starts_at, e.time_zone,
	COALESCE(inv.capacity, 0), COALESCE(inv.sold, 0),
	COALESCE(b.confirmed, 0), COALESCE(b.failed, 0), COALESCE(b.revenue, 0)`

const adminEventJoins = `
	LEFT JOIN LATERAL (
		SELECT sum(total_quantity) AS capacity,
		       sum(total_quantity - available_quantity) AS sold
		FROM ticket_inventory WHERE event_id = e.id
	) inv ON true
	LEFT JOIN LATERAL (
		SELECT count(*) FILTER (WHERE status = 'confirmed') AS confirmed,
		       count(*) FILTER (WHERE status = 'payment_failed') AS failed,
		       sum(total_price_cents) FILTER (WHERE status = 'confirmed') AS revenue
		FROM bookings WHERE event_id = e.id
	) b ON true`

func scanAdminEvent(row pgx.Row, e *AdminEvent) error {
	return row.Scan(&e.ID, &e.Name, &e.Venue, &e.StartsAt, &e.TimeZone,
		&e.Capacity, &e.Sold, &e.ConfirmedBookings, &e.FailedBookings, &e.RevenueCents)
}

// ListAdminEvents picks the page of events first, then adds figures for those
// events alone.
func (r *adminRepository) ListAdminEvents(ctx context.Context, f AdminFilter) ([]AdminEvent, error) {
	var args []any
	arg := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	}
	where := []string{"true"}
	if f.Query != "" {
		where = append(where, "lower(name) LIKE lower("+arg("%"+likeEscaper.Replace(f.Query)+"%")+`) ESCAPE '\'`)
	}
	if f.After != nil {
		where = append(where, "(starts_at, id) < ("+arg(f.After.StartsAt)+", "+arg(f.After.ID)+"::uuid)")
	}
	page := "SELECT * FROM events WHERE " + strings.Join(where, " AND ") +
		" ORDER BY starts_at DESC, id DESC LIMIT " + arg(f.Limit+1)

	rows, err := r.pool.Query(ctx, `SELECT `+adminEventColumns+`
		FROM (`+page+`) e`+adminEventJoins+`
		ORDER BY e.starts_at DESC, e.id DESC`, args...)
	if err != nil {
		return nil, fmt.Errorf("query admin events: %w", err)
	}
	defer rows.Close()
	events := []AdminEvent{}
	for rows.Next() {
		var e AdminEvent
		if err := scanAdminEvent(rows, &e); err != nil {
			return nil, fmt.Errorf("scan admin event: %w", err)
		}
		events = append(events, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read admin events: %w", err)
	}
	return events, nil
}

func (r *adminRepository) AdminEvent(ctx context.Context, id string) (AdminEventDetail, error) {
	var d AdminEventDetail
	err := scanAdminEvent(r.pool.QueryRow(ctx, `SELECT `+adminEventColumns+`
		FROM events e`+adminEventJoins+`
		WHERE e.id = $1`, id), &d.AdminEvent)
	if errors.Is(err, pgx.ErrNoRows) {
		return AdminEventDetail{}, ErrNotFound
	}
	if err != nil {
		return AdminEventDetail{}, fmt.Errorf("load admin event: %w", err)
	}

	rows, err := r.pool.Query(ctx, `
		SELECT i.tier, i.display_name, i.price_cents, i.total_quantity, i.available_quantity,
		       i.total_quantity - i.available_quantity,
		       COALESCE((
		           SELECT sum(bi.quantity * bi.unit_price_cents)
		           FROM booking_items bi
		           JOIN bookings b ON b.id = bi.booking_id AND b.status = 'confirmed'
		           WHERE bi.event_id = i.event_id AND bi.tier = i.tier
		       ), 0)
		FROM ticket_inventory i
		WHERE i.event_id = $1
		ORDER BY i.price_cents DESC, i.tier`, id)
	if err != nil {
		return AdminEventDetail{}, fmt.Errorf("load admin categories: %w", err)
	}
	d.Categories, err = pgx.CollectRows(rows, pgx.RowToStructByPos[AdminCategory])
	if err != nil {
		return AdminEventDetail{}, fmt.Errorf("load admin categories: %w", err)
	}
	return d, nil
}

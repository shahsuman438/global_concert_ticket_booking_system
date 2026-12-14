// Package testdb supports the integration tests that run against a real
// PostgreSQL database. Only tests import it.
//
// The tests are skipped unless TEST_DATABASE_URL is set, for example:
//
//	TEST_DATABASE_URL="postgres://concert:concert@localhost:5432/concert_test?sslmode=disable" go test ./...
//
// Test packages run in parallel against one database, so each passes its own
// scope to Main and only ever sweeps the fixtures of that scope.
package testdb

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"concert-booking/server/internal/database"
	"concert-booking/server/internal/tier"
)

var (
	pool       *pgxpool.Pool
	venue      string
	userPrefix string
)

// Main runs a package's tests. Call it from TestMain.
func Main(m *testing.M, scope string) {
	venue = "integration-test-" + scope
	userPrefix = "test-user-" + scope + "-"
	if url := os.Getenv("TEST_DATABASE_URL"); url != "" {
		ctx := context.Background()
		p, err := database.Connect(ctx, url, 0)
		if err != nil {
			fmt.Fprintln(os.Stderr, "connect test database:", err)
			os.Exit(1)
		}
		if err := database.Migrate(ctx, p, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
			fmt.Fprintln(os.Stderr, "migrate test database:", err)
			os.Exit(1)
		}
		if err := sweepLeftoverFixtures(ctx, p); err != nil {
			fmt.Fprintln(os.Stderr, "sweep leftover fixtures:", err)
			os.Exit(1)
		}
		pool = p
	}
	code := m.Run()
	if pool != nil {
		pool.Close()
	}
	os.Exit(code)
}

// Pool returns the test database, or skips the test if there is none.
func Pool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	if pool == nil {
		t.Skip("TEST_DATABASE_URL not set; skipping PostgreSQL integration test")
	}
	return pool
}

// Fixture is an isolated event with its own inventory and mock user.
type Fixture struct {
	Pool    *pgxpool.Pool
	EventID string
	UserID  string
}

// Category is one ticket category of a fixture event.
type Category struct {
	Code        string
	DisplayName string
	PriceCents  int
	Quantity    int
}

// NewFixture creates an event with the given quantity per tier code, using the
// three original tiers. The event and everything booked on it are deleted when
// the test ends.
func NewFixture(t *testing.T, inventory map[string]int) Fixture {
	t.Helper()
	categories := make([]Category, 0, len(inventory))
	for code, qty := range inventory {
		info, ok := tier.Lookup(code)
		if !ok {
			t.Fatalf("unknown tier %s", code)
		}
		categories = append(categories, Category{Code: code, DisplayName: info.DisplayName, PriceCents: info.PriceCents, Quantity: qty})
	}
	return NewCustomFixture(t, categories)
}

// NewCustomFixture creates an event with the given categories. The event and
// everything booked on it are deleted when the test ends.
func NewCustomFixture(t *testing.T, categories []Category) Fixture {
	t.Helper()
	db := Pool(t)
	ctx := context.Background()

	var eventID string
	if err := db.QueryRow(ctx, `
		INSERT INTO events (id, name, venue, starts_at)
		VALUES (gen_random_uuid(), $1, $2, now() + interval '30 days')
		RETURNING id::text`, "Test Event", venue).Scan(&eventID); err != nil {
		t.Fatalf("insert event: %v", err)
	}
	for _, c := range categories {
		if _, err := db.Exec(ctx, `
			INSERT INTO ticket_inventory (event_id, tier, display_name, price_cents, total_quantity, available_quantity)
			VALUES ($1, $2, $3, $4, $5, $5)`, eventID, c.Code, c.DisplayName, c.PriceCents, c.Quantity); err != nil {
			t.Fatalf("insert inventory: %v", err)
		}
	}

	f := Fixture{Pool: db, EventID: eventID, UserID: userPrefix + eventID}
	t.Cleanup(func() {
		if _, err := db.Exec(context.Background(),
			`DELETE FROM idempotency_records WHERE mock_user_id = $1`, f.UserID); err != nil {
			t.Errorf("cleanup idempotency records: %v", err)
		}
		deleteEvent(t, db, eventID)
	})
	return f
}

// Venue is the venue of this scope's fixtures. An event created through the
// API with this venue is swept if a run is interrupted; register it with
// CleanupEvent too.
func Venue() string { return venue }

// CleanupEvent deletes an event and everything booked on it when the test ends.
func CleanupEvent(t *testing.T, eventID string) {
	t.Helper()
	db := Pool(t)
	t.Cleanup(func() { deleteEvent(t, db, eventID) })
}

func deleteEvent(t *testing.T, db *pgxpool.Pool, eventID string) {
	steps := []string{
		// Another fixture's user may have booked this event.
		`DELETE FROM idempotency_records WHERE booking_id IN (SELECT id FROM bookings WHERE event_id = $1)`,
		`DELETE FROM task_queue WHERE metadata->'data'->>'bookingId' IN (SELECT id::text FROM bookings WHERE event_id = $1)`,
		`DELETE FROM bookings WHERE event_id = $1`,
		`DELETE FROM ticket_inventory WHERE event_id = $1`,
		`DELETE FROM events WHERE id = $1`,
	}
	for _, sql := range steps {
		if _, err := db.Exec(context.Background(), sql, eventID); err != nil {
			t.Errorf("cleanup %q: %v", sql, err)
		}
	}
}

// Available returns the tickets left in a tier.
func (f Fixture) Available(t *testing.T, tierCode string) int {
	t.Helper()
	var n int
	if err := f.Pool.QueryRow(context.Background(),
		`SELECT available_quantity FROM ticket_inventory WHERE event_id = $1 AND tier = $2`,
		f.EventID, tierCode).Scan(&n); err != nil {
		t.Fatalf("read available: %v", err)
	}
	return n
}

// Bookings returns the number of booking rows and their total quantity for a status.
func (f Fixture) Bookings(t *testing.T, status string) (rows, quantity int) {
	t.Helper()
	if err := f.Pool.QueryRow(context.Background(),
		`SELECT count(DISTINCT b.id), coalesce(sum(i.quantity), 0)
		 FROM bookings b LEFT JOIN booking_items i ON i.booking_id = b.id
		 WHERE b.event_id = $1 AND b.status = $2`,
		f.EventID, status).Scan(&rows, &quantity); err != nil {
		t.Fatalf("count bookings: %v", err)
	}
	return rows, quantity
}

// IdempotencyRecords counts the fixture user's stored keys.
func (f Fixture) IdempotencyRecords(t *testing.T) int {
	t.Helper()
	var n int
	if err := f.Pool.QueryRow(context.Background(),
		`SELECT count(*) FROM idempotency_records WHERE mock_user_id = $1`, f.UserID).Scan(&n); err != nil {
		t.Fatalf("count idempotency records: %v", err)
	}
	return n
}

// sweepLeftoverFixtures removes fixtures left behind by an interrupted run of
// this scope. It never touches the seed data or real bookings.
func sweepLeftoverFixtures(ctx context.Context, p *pgxpool.Pool) error {
	for _, q := range []struct{ sql, arg string }{
		{`DELETE FROM idempotency_records WHERE mock_user_id LIKE $1`, userPrefix + "%"},
		{`DELETE FROM task_queue WHERE metadata->'data'->>'bookingId' IN
			(SELECT b.id::text FROM bookings b JOIN events e ON e.id = b.event_id WHERE e.venue = $1)`, venue},
		{`DELETE FROM bookings WHERE event_id IN (SELECT id FROM events WHERE venue = $1)`, venue},
		{`DELETE FROM ticket_inventory WHERE event_id IN (SELECT id FROM events WHERE venue = $1)`, venue},
		{`DELETE FROM events WHERE venue = $1`, venue},
	} {
		if _, err := p.Exec(ctx, q.sql, q.arg); err != nil {
			return fmt.Errorf("sweep %q: %w", q.sql, err)
		}
	}
	return nil
}

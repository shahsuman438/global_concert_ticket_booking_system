package store

// Integration tests run against a real PostgreSQL database, because locking
// and transaction behaviour cannot be faked. They are skipped unless
// TEST_DATABASE_URL is set, for example:
//
//	TEST_DATABASE_URL="postgres://concert:concert@localhost:5432/concert_test?sslmode=disable" go test -race ./...
//
// Each test creates its own event and inventory with fresh IDs and deletes them
// afterwards, so tests are isolated from the seed data and from each other.

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"concert-booking/server/internal/booking"
	"concert-booking/server/internal/database"
)

var testPool *pgxpool.Pool

func TestMain(m *testing.M) {
	if url := os.Getenv("TEST_DATABASE_URL"); url != "" {
		ctx := context.Background()
		pool, err := database.Connect(ctx, url, 0)
		if err != nil {
			fmt.Fprintln(os.Stderr, "connect test database:", err)
			os.Exit(1)
		}
		if err := database.Migrate(ctx, pool, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
			fmt.Fprintln(os.Stderr, "migrate test database:", err)
			os.Exit(1)
		}
		if err := sweepLeftoverFixtures(ctx, pool); err != nil {
			fmt.Fprintln(os.Stderr, "sweep leftover fixtures:", err)
			os.Exit(1)
		}
		testPool = pool
	}
	code := m.Run()
	if testPool != nil {
		testPool.Close()
	}
	os.Exit(code)
}

func requireDB(t *testing.T) *Store {
	t.Helper()
	if testPool == nil {
		t.Skip("TEST_DATABASE_URL not set; skipping PostgreSQL integration test")
	}
	return New(testPool)
}

// fixture is an isolated event with its own inventory and mock user.
type fixture struct {
	store   *Store
	eventID string
	userID  string
}

// newFixture creates an event with the given quantity per tier code.
func newFixture(t *testing.T, inventory map[string]int) fixture {
	t.Helper()
	st := requireDB(t)
	ctx := context.Background()

	var eventID string
	if err := testPool.QueryRow(ctx, `
		INSERT INTO events (id, name, venue, starts_at)
		VALUES (gen_random_uuid(), $1, $2, now() + interval '30 days')
		RETURNING id::text`, testEventName, testEventVenue).Scan(&eventID); err != nil {
		t.Fatalf("insert event: %v", err)
	}
	for code, qty := range inventory {
		tier, ok := booking.LookupTier(code)
		if !ok {
			t.Fatalf("unknown tier %s", code)
		}
		if _, err := testPool.Exec(ctx, `
			INSERT INTO ticket_inventory (event_id, tier, price_cents, total_quantity, available_quantity)
			VALUES ($1, $2, $3, $4, $4)`, eventID, code, tier.PriceCents, qty); err != nil {
			t.Fatalf("insert inventory: %v", err)
		}
	}

	f := fixture{store: st, eventID: eventID, userID: testUserPrefix + eventID}
	t.Cleanup(func() {
		ctx := context.Background()
		steps := []struct {
			sql string
			arg string
		}{
			{`DELETE FROM idempotency_records WHERE mock_user_id = $1`, f.userID},
			{`DELETE FROM bookings WHERE event_id = $1`, eventID},
			{`DELETE FROM ticket_inventory WHERE event_id = $1`, eventID},
			{`DELETE FROM events WHERE id = $1`, eventID},
		}
		for _, s := range steps {
			if _, err := testPool.Exec(ctx, s.sql, s.arg); err != nil {
				t.Errorf("cleanup %q: %v", s.sql, err)
			}
		}
	})
	return f
}

// Fixture data is marked with these values so leftovers can be recognised.
const (
	testEventName  = "Test Event"
	testEventVenue = "integration-test-venue"
	testUserPrefix = "test-user-"
)

// sweepLeftoverFixtures removes fixture data left behind by an earlier run
// that was interrupted before its cleanup ran. It only matches rows created by
// newFixture, never the seed data or real bookings.
func sweepLeftoverFixtures(ctx context.Context, pool *pgxpool.Pool) error {
	for _, q := range []string{
		`DELETE FROM idempotency_records WHERE mock_user_id LIKE 'test-user-%'`,
		`DELETE FROM bookings WHERE event_id IN (SELECT id FROM events WHERE venue = $1)`,
		`DELETE FROM ticket_inventory WHERE event_id IN (SELECT id FROM events WHERE venue = $1)`,
		`DELETE FROM events WHERE venue = $1`,
	} {
		var args []any
		if !strings.Contains(q, "LIKE") {
			args = []any{testEventVenue}
		}
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			return fmt.Errorf("sweep %q: %w", q, err)
		}
	}
	return nil
}

func (f fixture) request(tier string, qty int, key string) booking.Request {
	req := booking.Request{
		EventID:        f.eventID,
		Tier:           tier,
		Quantity:       qty,
		MockUserID:     f.userID,
		IdempotencyKey: key,
	}
	req.Normalize()
	return req
}

func (f fixture) book(t *testing.T, req booking.Request) (booking.Result, error) {
	t.Helper()
	return f.store.Book(context.Background(), req, booking.LocalSimulator{})
}

func (f fixture) available(t *testing.T, tier string) int {
	t.Helper()
	var n int
	if err := testPool.QueryRow(context.Background(),
		`SELECT available_quantity FROM ticket_inventory WHERE event_id = $1 AND tier = $2`,
		f.eventID, tier).Scan(&n); err != nil {
		t.Fatalf("read available: %v", err)
	}
	return n
}

// bookings returns the number of booking rows and their total quantity for a status.
func (f fixture) bookings(t *testing.T, status string) (rows, quantity int) {
	t.Helper()
	if err := testPool.QueryRow(context.Background(),
		`SELECT count(DISTINCT b.id), coalesce(sum(i.quantity), 0)
		 FROM bookings b LEFT JOIN booking_items i ON i.booking_id = b.id
		 WHERE b.event_id = $1 AND b.status = $2`,
		f.eventID, status).Scan(&rows, &quantity); err != nil {
		t.Fatalf("count bookings: %v", err)
	}
	return rows, quantity
}

func (f fixture) idempotencyRecords(t *testing.T) int {
	t.Helper()
	var n int
	if err := testPool.QueryRow(context.Background(),
		`SELECT count(*) FROM idempotency_records WHERE mock_user_id = $1`, f.userID).Scan(&n); err != nil {
		t.Fatalf("count idempotency records: %v", err)
	}
	return n
}

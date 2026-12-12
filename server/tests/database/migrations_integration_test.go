package database_test

import (
	"context"
	"os"
	"testing"

	"concert-booking/server/internal/database"
)

// Bookings made before 0003 get a matching booking_items row. The migrations
// run in a throwaway schema, so the shared tables are not touched.
func TestBookingItemsBackfill(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set; skipping PostgreSQL integration test")
	}
	ctx := context.Background()
	pool, err := database.Connect(ctx, url, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	// One transaction, rolled back at the end, removes the schema again.
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	exec := func(sql string) {
		t.Helper()
		if _, err := tx.Exec(ctx, sql); err != nil {
			t.Fatalf("exec: %v", err)
		}
	}
	migrate := func(name string) {
		t.Helper()
		sql, err := os.ReadFile("../../internal/database/migrations/" + name)
		if err != nil {
			t.Fatal(err)
		}
		exec(string(sql))
	}

	exec(`CREATE SCHEMA backfill_test`)
	exec(`SET LOCAL search_path TO backfill_test`)
	migrate("0001_init.sql")
	migrate("0002_seed.sql")
	exec(`INSERT INTO bookings (id, event_id, tier, quantity, unit_price_cents, total_price_cents, status, mock_user_id)
		VALUES (gen_random_uuid(), '4b7f6c1e-8a1d-4c55-9f0e-2a6f3c1d9e10', 'VIP', 2, 10000, 20000, 'confirmed', 'old-user')`)
	migrate("0003_booking_items.sql")

	var matching int
	if err := tx.QueryRow(ctx, `
		SELECT count(*) FROM bookings b JOIN booking_items i
		  ON i.booking_id = b.id AND i.event_id = b.event_id AND i.tier = b.tier
		 AND i.quantity = b.quantity AND i.unit_price_cents = b.unit_price_cents`).Scan(&matching); err != nil {
		t.Fatal(err)
	}
	if matching != 1 {
		t.Fatalf("matching booking_items rows = %d, want 1", matching)
	}
}

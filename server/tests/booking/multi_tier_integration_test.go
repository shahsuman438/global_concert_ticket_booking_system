package booking_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"

	. "concert-booking/server/internal/booking"
)

const testEmail = "fan.private@example.com"

// multiRequest is a request in the items form, with an email.
func (f fixture) multiRequest(key string, items ...Item) Request {
	req := Request{
		EventID:        f.eventID,
		Items:          items,
		Email:          testEmail,
		MockUserID:     f.userID,
		IdempotencyKey: key,
	}
	req.Normalize()
	return req
}

func (f fixture) wantAvailable(t *testing.T, want map[string]int) {
	t.Helper()
	for tier, n := range want {
		if got := f.available(t, tier); got != n {
			t.Errorf("%s available = %d, want %d", tier, got, n)
		}
	}
}

func TestBookSeveralTiers(t *testing.T) {
	f := newFixture(t, map[string]int{"VIP": 10, "FRONT_ROW": 10})

	res, err := f.book(t, f.multiRequest("key-1",
		Item{Tier: "FRONT_ROW", Quantity: 3}, Item{Tier: "VIP", Quantity: 5}))
	if err != nil {
		t.Fatal(err)
	}
	b := decode(t, res).Booking
	want := []BookingItem{
		{Tier: "VIP", Quantity: 5, UnitPriceCents: 10000, LineTotalCents: 50000},
		{Tier: "FRONT_ROW", Quantity: 3, UnitPriceCents: 5000, LineTotalCents: 15000},
	}
	if res.Status != http.StatusCreated || b.TotalPriceCents != 65000 || len(b.Items) != 2 ||
		b.Items[0] != want[0] || b.Items[1] != want[1] || b.Quantity != 0 {
		t.Fatalf("unexpected response: %d %s", res.Status, res.Body)
	}
	if bytes.Contains(res.Body, []byte(testEmail)) {
		t.Fatal("the response must not echo the email")
	}
	f.wantAvailable(t, map[string]int{"VIP": 5, "FRONT_ROW": 7})
	if rows, qty := f.bookings(t, StatusConfirmed); rows != 1 || qty != 8 {
		t.Fatalf("rows=%d qty=%d, want 1 and 8", rows, qty)
	}
	var email string
	if err := testPool.QueryRow(context.Background(),
		`SELECT customer_email FROM bookings WHERE id = $1`, b.ID).Scan(&email); err != nil {
		t.Fatal(err)
	}
	if email != testEmail {
		t.Fatalf("stored email = %q", email)
	}
}

func TestBookSeveralTiersIsAllOrNothing(t *testing.T) {
	f := newFixture(t, map[string]int{"VIP": 1, "FRONT_ROW": 0, "GA": 10})

	_, err := f.book(t, f.multiRequest("key-1",
		Item{Tier: "GA", Quantity: 2}, Item{Tier: "VIP", Quantity: 2},
		Item{Tier: "FRONT_ROW", Quantity: 1}))
	var de *Error
	if !errors.As(err, &de) || de.Code != CodeInsufficientInventory {
		t.Fatalf("want INSUFFICIENT_INVENTORY, got %v", err)
	}
	want := []Shortage{{Tier: "VIP", Available: 1, DisplayName: "VIP"}, {Tier: "FRONT_ROW", Available: 0, DisplayName: "Front Row"}}
	details, _ := de.Details.([]Shortage)
	if len(details) != 2 || details[0] != want[0] || details[1] != want[1] {
		t.Fatalf("details = %+v, want %+v", de.Details, want)
	}
	if de.Message != "Only 1 VIP ticket remains. Front Row tickets are sold out." {
		t.Fatalf("message = %q", de.Message)
	}
	f.wantAvailable(t, map[string]int{"VIP": 1, "FRONT_ROW": 0, "GA": 10})
	if n := f.idempotencyRecords(t); n != 0 {
		t.Fatalf("key must be released, found %d records", n)
	}
}

func TestDeclinedSeveralTiersConsumesNothing(t *testing.T) {
	f := newFixture(t, map[string]int{"VIP": 5, "GA": 5})
	req := f.multiRequest("key-1", Item{Tier: "VIP", Quantity: 1}, Item{Tier: "GA", Quantity: 2})
	req.SimulatePaymentFailure = true

	res, err := f.book(t, req)
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != http.StatusPaymentRequired {
		t.Fatalf("got %d %s", res.Status, res.Body)
	}
	f.wantAvailable(t, map[string]int{"VIP": 5, "GA": 5})
	if rows, qty := f.bookings(t, StatusPaymentFailed); rows != 1 || qty != 3 {
		t.Fatalf("rows=%d qty=%d, want 1 and 3", rows, qty)
	}
}

func TestReplayIgnoresItemOrderAndRejectsChanges(t *testing.T) {
	f := newFixture(t, map[string]int{"VIP": 10, "GA": 10})
	vip, ga := Item{Tier: "VIP", Quantity: 2}, Item{Tier: "GA", Quantity: 1}

	first, err := f.book(t, f.multiRequest("key-1", vip, ga))
	if err != nil {
		t.Fatal(err)
	}
	second, err := f.book(t, f.multiRequest("key-1", ga, vip))
	if err != nil {
		t.Fatal(err)
	}
	if !second.Replayed || !bytes.Equal(first.Body, second.Body) {
		t.Fatalf("want an identical replay, got %v %s", second.Replayed, second.Body)
	}

	otherQty := f.multiRequest("key-1", vip, Item{Tier: "GA", Quantity: 2})
	otherEmail := f.multiRequest("key-1", vip, ga)
	otherEmail.Email = "someone.else@example.com"
	for name, req := range map[string]Request{"quantity": otherQty, "email": otherEmail} {
		if _, err := f.book(t, req); !errors.Is(err, ErrIdempotencyKeyReused) {
			t.Errorf("changed %s: want IDEMPOTENCY_KEY_REUSED, got %v", name, err)
		}
	}
	f.wantAvailable(t, map[string]int{"VIP": 8, "GA": 9})
}

func TestStartedEventIsClosedButStillReplays(t *testing.T) {
	f := newFixture(t, map[string]int{"GA": 10})
	booked := f.request("GA", 1, "key-1")
	if _, err := f.book(t, booked); err != nil {
		t.Fatal(err)
	}
	if _, err := testPool.Exec(context.Background(),
		`UPDATE events SET starts_at = now() - interval '1 minute' WHERE id = $1`, f.eventID); err != nil {
		t.Fatal(err)
	}

	if _, err := f.book(t, f.request("GA", 1, "key-2")); !errors.Is(err, ErrEventClosed) {
		t.Fatalf("want EVENT_CLOSED, got %v", err)
	}
	if n := f.idempotencyRecords(t); n != 1 {
		t.Fatalf("records = %d, want only the first booking's", n)
	}
	res, err := f.book(t, booked)
	if err != nil || !res.Replayed {
		t.Fatalf("replay after start: %v %+v", err, res)
	}
	f.wantAvailable(t, map[string]int{"GA": 9})
}

// Waits out the real lock timeout, so it takes a few seconds.
func TestLockTimeoutFreesTheKey(t *testing.T) {
	f := newFixture(t, map[string]int{"GA": 10})
	ctx := context.Background()
	holder, err := testPool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Rollback(ctx) //nolint:errcheck
	if _, err := holder.Exec(ctx,
		`SELECT 1 FROM ticket_inventory WHERE event_id = $1 FOR UPDATE`, f.eventID); err != nil {
		t.Fatal(err)
	}

	req := f.request("GA", 1, "key-1")
	if _, err := f.book(t, req); !errors.Is(err, ErrServiceBusy) {
		t.Fatalf("want SERVICE_BUSY, got %v", err)
	}
	if err := holder.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	res, err := f.book(t, req)
	if err != nil || res.Status != http.StatusCreated {
		t.Fatalf("retry with the same key: %v %+v", err, res)
	}
}

// Overlapping tier sets, listed in different orders: no deadlock, no oversell.
func TestConcurrentSeveralTiersConserveInventory(t *testing.T) {
	const stock, attempts = 15, 60
	f := newFixture(t, map[string]int{"VIP": stock, "FRONT_ROW": stock, "GA": stock})
	sets := [][]string{{"VIP", "GA"}, {"GA", "VIP"}, {"FRONT_ROW", "VIP"}, {"GA", "FRONT_ROW"}, {"GA", "FRONT_ROW", "VIP"}}

	reqs := make([]Request, attempts)
	for i := range reqs {
		var items []Item
		for _, tier := range sets[i%len(sets)] {
			items = append(items, Item{Tier: tier, Quantity: 1 + i%3})
		}
		reqs[i] = f.multiRequest(fmt.Sprintf("key-%d", i), items...)
	}

	sold := map[string]int{}
	for i, o := range runConcurrently(f, reqs) {
		switch {
		case o.err == nil && o.res.Status == http.StatusCreated:
			for _, l := range reqs[i].Lines() {
				sold[l.Tier] += l.Quantity
			}
		case errors.Is(o.err, ErrInsufficientInventory):
		default:
			t.Fatalf("unexpected outcome: %+v %v", o.res, o.err)
		}
	}
	for _, tier := range []string{"VIP", "FRONT_ROW", "GA"} {
		if got := f.available(t, tier); got < 0 || got+sold[tier] != stock {
			t.Errorf("%s: available %d + sold %d != %d", tier, got, sold[tier], stock)
		}
	}
}

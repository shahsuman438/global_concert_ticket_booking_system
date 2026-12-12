package store

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"concert-booking/server/internal/booking"
)

type responseBody struct {
	Error *struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
	Booking booking.Booking `json:"booking"`
}

func decode(t *testing.T, res booking.Result) responseBody {
	t.Helper()
	var body responseBody
	if err := json.Unmarshal(res.Body, &body); err != nil {
		t.Fatalf("decode body %s: %v", res.Body, err)
	}
	return body
}

func TestBookConfirmed(t *testing.T) {
	f := newFixture(t, map[string]int{"VIP": 5})

	res, err := f.book(t, f.request("VIP", 2, "key-1"))
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != http.StatusCreated || res.Replayed {
		t.Fatalf("got status %d replayed=%v", res.Status, res.Replayed)
	}
	b := decode(t, res).Booking
	if b.ID == "" || b.Status != booking.StatusConfirmed || b.Quantity != 2 ||
		b.UnitPriceCents != 10000 || b.TotalPriceCents != 20000 || b.EventID != f.eventID {
		t.Fatalf("unexpected booking: %+v", b)
	}
	if got := f.available(t, "VIP"); got != 3 {
		t.Fatalf("available = %d, want 3", got)
	}
}

func TestBookPaymentFailedDoesNotConsumeInventory(t *testing.T) {
	f := newFixture(t, map[string]int{"FRONT_ROW": 5})
	req := f.request("FRONT_ROW", 2, "key-1")
	req.SimulatePaymentFailure = true

	res, err := f.book(t, req)
	if err != nil {
		t.Fatal(err)
	}
	body := decode(t, res)
	if res.Status != http.StatusPaymentRequired || body.Error == nil || body.Error.Code != booking.CodePaymentFailed {
		t.Fatalf("got %d %s", res.Status, res.Body)
	}
	if body.Booking.Status != booking.StatusPaymentFailed || body.Booking.TotalPriceCents != 10000 {
		t.Fatalf("unexpected booking: %+v", body.Booking)
	}
	if got := f.available(t, "FRONT_ROW"); got != 5 {
		t.Fatalf("available = %d, want 5 (unchanged)", got)
	}
	if rows, _ := f.bookings(t, booking.StatusPaymentFailed); rows != 1 {
		t.Fatalf("payment_failed rows = %d, want 1", rows)
	}
}

func TestBookInsufficientInventoryRollsBackAndFreesKey(t *testing.T) {
	f := newFixture(t, map[string]int{"VIP": 1})

	_, err := f.book(t, f.request("VIP", 2, "key-1"))
	var de *booking.Error
	if !errors.As(err, &de) || de.Code != booking.CodeInsufficientInventory {
		t.Fatalf("want INSUFFICIENT_INVENTORY, got %v", err)
	}
	if de.Message != "Only 1 VIP ticket remains." {
		t.Fatalf("message = %q", de.Message)
	}
	if got := f.available(t, "VIP"); got != 1 {
		t.Fatalf("available = %d, want 1", got)
	}
	if rows, _ := f.bookings(t, booking.StatusConfirmed); rows != 0 {
		t.Fatal("no booking should be written")
	}
	if n := f.idempotencyRecords(t); n != 0 {
		t.Fatalf("idempotency key must be released, found %d records", n)
	}

	// The key was not consumed, so it can be used for a booking that fits.
	res, err := f.book(t, f.request("VIP", 1, "key-1"))
	if err != nil || res.Status != http.StatusCreated {
		t.Fatalf("retry with same key: %v %+v", err, res)
	}
}

func TestBookUnknownEventOrTier(t *testing.T) {
	f := newFixture(t, map[string]int{"GA": 5})

	missingEvent := f.request("GA", 1, "key-1")
	missingEvent.EventID = "00000000-0000-0000-0000-000000000000"
	if _, err := f.book(t, missingEvent); !errors.Is(err, booking.ErrEventNotFound) {
		t.Fatalf("unknown event: want EVENT_NOT_FOUND, got %v", err)
	}

	// The event exists but has no VIP inventory.
	if _, err := f.book(t, f.request("VIP", 1, "key-2")); !errors.Is(err, booking.ErrEventNotFound) {
		t.Fatalf("missing tier: want EVENT_NOT_FOUND, got %v", err)
	}
	if n := f.idempotencyRecords(t); n != 0 {
		t.Fatalf("404 must not consume keys, found %d records", n)
	}
}

func TestReplayReturnsOriginalResponse(t *testing.T) {
	for _, simulateFailure := range []bool{false, true} {
		name := "confirmed"
		wantStatus := http.StatusCreated
		if simulateFailure {
			name, wantStatus = "payment_failed", http.StatusPaymentRequired
		}
		t.Run(name, func(t *testing.T) {
			f := newFixture(t, map[string]int{"GA": 10})
			req := f.request("GA", 3, "key-1")
			req.SimulatePaymentFailure = simulateFailure

			first, err := f.book(t, req)
			if err != nil {
				t.Fatal(err)
			}
			second, err := f.book(t, req)
			if err != nil {
				t.Fatal(err)
			}

			if first.Status != wantStatus || second.Status != wantStatus {
				t.Fatalf("statuses %d/%d, want %d", first.Status, second.Status, wantStatus)
			}
			if first.Replayed || !second.Replayed {
				t.Fatalf("replayed flags %v/%v, want false/true", first.Replayed, second.Replayed)
			}
			if !bytes.Equal(first.Body, second.Body) {
				t.Fatalf("replay body differs:\n%s\n%s", first.Body, second.Body)
			}

			wantAvailable := 7
			if simulateFailure {
				wantAvailable = 10
			}
			if got := f.available(t, "GA"); got != wantAvailable {
				t.Fatalf("available = %d, want %d (no second decrement)", got, wantAvailable)
			}
			confirmed, _ := f.bookings(t, booking.StatusConfirmed)
			failed, _ := f.bookings(t, booking.StatusPaymentFailed)
			if confirmed+failed != 1 {
				t.Fatalf("booking rows = %d, want 1", confirmed+failed)
			}
		})
	}
}

func TestKeyReuseWithDifferentPayload(t *testing.T) {
	f := newFixture(t, map[string]int{"GA": 10})

	if _, err := f.book(t, f.request("GA", 1, "key-1")); err != nil {
		t.Fatal(err)
	}
	_, err := f.book(t, f.request("GA", 2, "key-1"))
	if !errors.Is(err, booking.ErrIdempotencyKeyReused) {
		t.Fatalf("want IDEMPOTENCY_KEY_REUSED, got %v", err)
	}
	if got := f.available(t, "GA"); got != 9 {
		t.Fatalf("available = %d, want 9 (only the first booking)", got)
	}
}

func TestListEventsIncludesTiersInPriceOrder(t *testing.T) {
	f := newFixture(t, map[string]int{"GA": 30, "VIP": 10, "FRONT_ROW": 20})

	events, err := f.store.ListEvents(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range events {
		if e.ID != f.eventID {
			continue
		}
		want := []Tier{
			{Tier: "VIP", DisplayName: "VIP", PriceCents: 10000, TotalQuantity: 10, AvailableQuantity: 10},
			{Tier: "FRONT_ROW", DisplayName: "Front Row", PriceCents: 5000, TotalQuantity: 20, AvailableQuantity: 20},
			{Tier: "GA", DisplayName: "General Admission", PriceCents: 1000, TotalQuantity: 30, AvailableQuantity: 30},
		}
		if len(e.Tiers) != len(want) {
			t.Fatalf("tiers = %+v", e.Tiers)
		}
		for i := range want {
			if e.Tiers[i] != want[i] {
				t.Errorf("tier %d = %+v, want %+v", i, e.Tiers[i], want[i])
			}
		}
		return
	}
	t.Fatal("fixture event not listed")
}

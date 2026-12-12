package store

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"testing"

	"concert-booking/server/internal/booking"
)

type outcome struct {
	res booking.Result
	err error
}

// runConcurrently starts every request at the same moment (behind a shared
// barrier) and returns their outcomes in request order.
func runConcurrently(f fixture, reqs []booking.Request) []outcome {
	out := make([]outcome, len(reqs))
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i, req := range reqs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			res, err := f.store.Book(context.Background(), req, booking.LocalSimulator{})
			out[i] = outcome{res, err}
		}()
	}
	close(start)
	wg.Wait()
	return out
}

// More requests than tickets: exactly the available tickets are sold.
func TestConcurrentBookingsNeverOversell(t *testing.T) {
	const stock, attempts = 10, 50
	f := newFixture(t, map[string]int{"GA": stock})

	reqs := make([]booking.Request, attempts)
	for i := range reqs {
		reqs[i] = f.request("GA", 1, fmt.Sprintf("key-%d", i))
	}

	created, rejected := 0, 0
	for _, o := range runConcurrently(f, reqs) {
		switch {
		case o.err == nil && o.res.Status == http.StatusCreated:
			created++
		case errors.Is(o.err, booking.ErrInsufficientInventory):
			rejected++
		default:
			t.Fatalf("unexpected outcome: %+v %v", o.res, o.err)
		}
	}

	if created != stock || rejected != attempts-stock {
		t.Fatalf("created=%d rejected=%d, want %d/%d", created, rejected, stock, attempts-stock)
	}
	if got := f.available(t, "GA"); got != 0 {
		t.Fatalf("available = %d, want 0", got)
	}
	if _, qty := f.bookings(t, booking.StatusConfirmed); qty != stock {
		t.Fatalf("confirmed quantity = %d, want %d", qty, stock)
	}
}

// Mixed quantities: whatever succeeds, confirmed tickets plus remaining stock
// always equal the starting stock, and stock never goes negative.
func TestConcurrentMixedQuantitiesConserveInventory(t *testing.T) {
	const stock, attempts = 10, 30
	f := newFixture(t, map[string]int{"VIP": stock})

	reqs := make([]booking.Request, attempts)
	for i := range reqs {
		reqs[i] = f.request("VIP", 1+i%4, fmt.Sprintf("key-%d", i))
	}

	confirmedQty := 0
	for i, o := range runConcurrently(f, reqs) {
		switch {
		case o.err == nil && o.res.Status == http.StatusCreated:
			confirmedQty += reqs[i].Quantity
		case errors.Is(o.err, booking.ErrInsufficientInventory):
		default:
			t.Fatalf("unexpected outcome: %+v %v", o.res, o.err)
		}
	}

	available := f.available(t, "VIP")
	_, dbQty := f.bookings(t, booking.StatusConfirmed)
	if available < 0 || dbQty > stock {
		t.Fatalf("oversold: available=%d confirmed=%d", available, dbQty)
	}
	if dbQty != confirmedQty || dbQty+available != stock {
		t.Fatalf("confirmed (responses)=%d confirmed (db)=%d available=%d, stock %d",
			confirmedQty, dbQty, available, stock)
	}
}

// The same key sent many times at once creates exactly one booking; every
// other request is a replay of that booking's response.
func TestConcurrentSameKeyBooksOnce(t *testing.T) {
	const attempts, qty = 20, 3
	f := newFixture(t, map[string]int{"GA": 10})

	reqs := make([]booking.Request, attempts)
	for i := range reqs {
		reqs[i] = f.request("GA", qty, "same-key")
	}

	results := runConcurrently(f, reqs)
	replays := 0
	for _, o := range results {
		if o.err != nil || o.res.Status != http.StatusCreated {
			t.Fatalf("unexpected outcome: %+v %v", o.res, o.err)
		}
		if !bytes.Equal(o.res.Body, results[0].res.Body) {
			t.Fatalf("bodies differ:\n%s\n%s", o.res.Body, results[0].res.Body)
		}
		if o.res.Replayed {
			replays++
		}
	}

	if replays != attempts-1 {
		t.Fatalf("replays = %d, want %d", replays, attempts-1)
	}
	if rows, _ := f.bookings(t, booking.StatusConfirmed); rows != 1 {
		t.Fatalf("booking rows = %d, want 1", rows)
	}
	if got := f.available(t, "GA"); got != 10-qty {
		t.Fatalf("available = %d, want %d", got, 10-qty)
	}
}

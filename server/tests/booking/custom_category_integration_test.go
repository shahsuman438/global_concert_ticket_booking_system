package booking_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http"
	"testing"

	"concert-booking/server/tests/testdb"

	. "concert-booking/server/internal/booking"
)

// newCustomFixture creates an event with admin-named categories.
func newCustomFixture(t *testing.T, categories []testdb.Category) fixture {
	t.Helper()
	f := testdb.NewCustomFixture(t, categories)
	testPool = f.Pool
	service := NewService(NewRepository(f.Pool), LocalSimulator{})
	return fixture{Fixture: f, service: service, eventID: f.EventID, userID: f.UserID}
}

func (f fixture) itemsRequest(key string, items ...Item) Request {
	req := Request{EventID: f.eventID, Items: items, MockUserID: f.userID, IdempotencyKey: key}
	req.Normalize()
	return req
}

func TestBookCustomCategories(t *testing.T) {
	f := newCustomFixture(t, []testdb.Category{
		{Code: "FLOOR", DisplayName: "Floor Standing", PriceCents: 8950, Quantity: 5},
		{Code: "BALCONY", DisplayName: "Balcony", PriceCents: 4500, Quantity: 1},
	})

	res, err := f.book(t, f.itemsRequest("k-1", Item{Tier: "BALCONY", Quantity: 1}, Item{Tier: "FLOOR", Quantity: 2}))
	if err != nil || res.Status != http.StatusCreated {
		t.Fatalf("book: %+v %v", res, err)
	}
	var body struct{ Booking Booking }
	if err := json.Unmarshal(res.Body, &body); err != nil {
		t.Fatal(err)
	}
	if body.Booking.TotalPriceCents != 2*8950+4500 {
		t.Fatalf("total = %d", body.Booking.TotalPriceCents)
	}
	if got := body.Booking.Items[0].Tier + "," + body.Booking.Items[1].Tier; got != "BALCONY,FLOOR" {
		t.Fatalf("custom categories are ordered by code, got %s", got)
	}

	// The shortage message uses the admin's name for the category.
	_, err = f.book(t, f.itemsRequest("k-2", Item{Tier: "BALCONY", Quantity: 1}))
	var de *Error
	if !errors.As(err, &de) || de.Message != "Balcony tickets are sold out." {
		t.Fatalf("want sold-out message, got %v", err)
	}

	// A category the event does not sell.
	if _, err := f.book(t, f.itemsRequest("k-3", Item{Tier: "VIP", Quantity: 1})); !errors.Is(err, ErrEventNotFound) {
		t.Fatalf("want EVENT_NOT_FOUND, got %v", err)
	}
}

// Ten categories, overlapping requests in random order: no deadlock, no
// oversell, and sold plus remaining equals the starting stock for each.
func TestConcurrentTenCategoryBookings(t *testing.T) {
	const perCategory, attempts = 6, 40
	var categories []testdb.Category
	for i := range 10 {
		categories = append(categories, testdb.Category{
			Code: fmt.Sprintf("CAT_%02d", i), DisplayName: fmt.Sprintf("Category %d", i),
			PriceCents: 1000 + i, Quantity: perCategory,
		})
	}
	f := newCustomFixture(t, categories)

	reqs := make([]Request, attempts)
	for i := range reqs {
		picked := rand.Perm(10)[:3]
		items := make([]Item, len(picked))
		for j, c := range picked {
			items[j] = Item{Tier: categories[c].Code, Quantity: 1}
		}
		reqs[i] = f.itemsRequest(fmt.Sprintf("key-%d", i), items...)
	}

	for _, o := range runConcurrently(f, reqs) {
		if o.err != nil && !errors.Is(o.err, ErrInsufficientInventory) {
			t.Fatalf("unexpected outcome: %+v %v", o.res, o.err)
		}
	}

	_, sold := f.bookings(t, StatusConfirmed)
	remaining := 0
	for _, c := range categories {
		left := f.available(t, c.Code)
		if left < 0 || left > perCategory {
			t.Fatalf("%s: %d left", c.Code, left)
		}
		remaining += left
	}
	if sold+remaining != perCategory*len(categories) {
		t.Fatalf("sold %d + remaining %d != %d", sold, remaining, perCategory*len(categories))
	}
}

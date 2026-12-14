package event_test

import (
	"context"
	"errors"
	"testing"

	. "concert-booking/server/internal/event"
)

type fakeRepository struct {
	events []Event
	err    error
}

func (f fakeRepository) ListEvents(context.Context, Filter) ([]Event, error) { return f.events, f.err }

func (f fakeRepository) GetEvent(context.Context, string) (Event, error) {
	if f.err != nil {
		return Event{}, f.err
	}
	return f.events[0], nil
}

func TestListReportsWhetherAnotherPageFollows(t *testing.T) {
	repo := fakeRepository{events: []Event{{ID: "1"}, {ID: "2"}, {ID: "3"}}}
	for limit, want := range map[int]struct {
		n    int
		more bool
	}{2: {2, true}, 3: {3, false}, 4: {3, false}} {
		page, err := NewService(repo).List(context.Background(), Filter{Limit: limit})
		if err != nil || len(page.Events) != want.n || page.More != want.more {
			t.Errorf("limit %d: got %d events, more=%v, err=%v", limit, len(page.Events), page.More, err)
		}
	}
}

func TestListSummaries(t *testing.T) {
	tiers := func(vipLeft, gaLeft int) []Tier {
		return []Tier{
			{Tier: "VIP", PriceCents: 10000, TotalQuantity: 10, AvailableQuantity: vipLeft},
			{Tier: "GA", PriceCents: 1000, TotalQuantity: 10, AvailableQuantity: gaLeft},
		}
	}
	cases := []struct {
		name  string
		tiers []Tier
		want  string
		price int
	}{
		{"over a tenth left", tiers(0, 3), AvailabilityAvailable, 1000},
		{"a tenth left", tiers(0, 2), AvailabilityFewLeft, 1000},
		{"none left", tiers(0, 0), AvailabilitySoldOut, 1000},
		{"no inventory", []Tier{}, AvailabilitySoldOut, 0},
	}
	for _, tc := range cases {
		repo := fakeRepository{events: []Event{{Tiers: tc.tiers}}}
		page, err := NewService(repo).List(context.Background(), Filter{Limit: 1})
		if err != nil {
			t.Fatal(err)
		}
		if got := page.Events[0]; got.Availability != tc.want || got.MinPriceCents != tc.price {
			t.Errorf("%s: got %s from %d", tc.name, got.Availability, got.MinPriceCents)
		}
	}
}

// Category names are data: the service passes the stored name on unchanged.
func TestGetKeepsStoredNamesAndPassesErrorsOn(t *testing.T) {
	repo := fakeRepository{events: []Event{{Tiers: []Tier{{Tier: "BALCONY", DisplayName: "Balcony"}}}}}
	e, err := NewService(repo).Get(context.Background(), "id")
	if err != nil || e.Tiers[0].DisplayName != "Balcony" {
		t.Fatalf("got %+v, %v", e, err)
	}
	if _, err := NewService(fakeRepository{err: ErrNotFound}).Get(context.Background(), "id"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("got %v", err)
	}
}

package event_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"concert-booking/server/tests/testdb"

	. "concert-booking/server/internal/event"
)

var testPool *pgxpool.Pool

func TestMain(m *testing.M) { testdb.Main(m, "event") }

func newTestService(t *testing.T) Service {
	t.Helper()
	return NewService(NewRepository(testdb.Pool(t)))
}

type fixture struct{ eventID string }

func newFixture(t *testing.T, inventory map[string]int) fixture {
	t.Helper()
	f := testdb.NewFixture(t, inventory)
	testPool = f.Pool
	return fixture{eventID: f.EventID}
}

// searchTag is unique to one test, so that searching for it excludes the seed
// data and other tests' events.
func searchTag() string { return fmt.Sprintf("zz%d", time.Now().UnixNano()) }

// namedEvent creates a fixture event with the given name and start time.
func namedEvent(t *testing.T, name string, startsAt time.Time, inventory map[string]int) fixture {
	t.Helper()
	f := newFixture(t, inventory)
	if _, err := testPool.Exec(context.Background(),
		`UPDATE events SET name = $2, starts_at = $3 WHERE id = $1`, f.eventID, name, startsAt); err != nil {
		t.Fatalf("update event: %v", err)
	}
	return f
}

func future(days int) time.Time {
	return time.Now().AddDate(0, 0, days).Truncate(time.Microsecond)
}

func list(t *testing.T, filter Filter) ([]Summary, bool) {
	t.Helper()
	if filter.Limit == 0 {
		filter.Limit = 50
	}
	page, err := newTestService(t).List(context.Background(), filter)
	if err != nil {
		t.Fatal(err)
	}
	return page.Events, page.More
}

func ids(events []Summary) []string {
	out := []string{}
	for _, e := range events {
		out = append(out, e.ID)
	}
	return out
}

func TestListEventsPagesInOrderWithoutDuplicates(t *testing.T) {
	testdb.Pool(t)
	tag := searchTag()
	tie := future(10)
	one := map[string]int{"GA": 1}

	// Three events share a start time, so pages split inside a tie.
	late := namedEvent(t, tag, future(20), one)
	tied := []string{
		namedEvent(t, tag, tie, one).eventID,
		namedEvent(t, tag, tie, one).eventID,
		namedEvent(t, tag, tie, one).eventID,
	}
	early := namedEvent(t, tag, future(5), one)
	namedEvent(t, tag, future(-1), one) // past: never listed
	slices.Sort(tied)
	want := append(append([]string{early.eventID}, tied...), late.eventID)

	var got []string
	filter := Filter{Query: tag, Limit: 2}
	for {
		page, more := list(t, filter)
		got = append(got, ids(page)...)
		if !more {
			break
		}
		last := page[len(page)-1]
		filter.After = &Position{StartsAt: last.StartsAt, ID: last.ID}
		if len(got) > len(want) {
			t.Fatal("paging does not end")
		}
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v\nwant %v", got, want)
	}
}

func TestListEventsSearchesNamesLiterally(t *testing.T) {
	testdb.Pool(t)
	tag := searchTag()
	percent := namedEvent(t, tag+" 100% Live", future(1), map[string]int{"GA": 1})
	underscore := namedEvent(t, tag+" a_b", future(2), map[string]int{"GA": 1})
	other := namedEvent(t, tag+" 100 axb", future(3), map[string]int{"GA": 1})

	cases := map[string][]string{
		tag:                 {percent.eventID, underscore.eventID, other.eventID},
		tag + " 100% l":     {percent.eventID},
		tag + " A_B":        {underscore.eventID},
		tag + ` \`:          {},
		tag + " no-such-ev": {},
	}
	for query, want := range cases {
		events, _ := list(t, Filter{Query: query})
		if got := ids(events); !slices.Equal(got, want) {
			t.Errorf("q=%q: got %v, want %v", query, got, want)
		}
	}
}

func TestListEventsDateRange(t *testing.T) {
	testdb.Pool(t)
	tag := searchTag()
	from := future(40).Truncate(24 * time.Hour)
	until := from.Add(24 * time.Hour)
	one := map[string]int{"GA": 1}

	namedEvent(t, tag, from.Add(-time.Microsecond), one)
	first := namedEvent(t, tag, from, one)
	last := namedEvent(t, tag, until.Add(-time.Microsecond), one)
	namedEvent(t, tag, until, one)

	events, _ := list(t, Filter{Query: tag, StartsFrom: &from, StartsUntil: &until})
	if got, want := ids(events), []string{first.eventID, last.eventID}; !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestListEventsSummaries(t *testing.T) {
	testdb.Pool(t)
	tag := searchTag()
	cases := []struct {
		name      string
		remaining int // of 20 VIP + GA seats in total
		want      string
	}{
		{"available", 3, AvailabilityAvailable},
		{"few left", 2, AvailabilityFewLeft},
		{"sold out", 0, AvailabilitySoldOut},
	}
	fixtures := make([]fixture, len(cases))
	for i, tc := range cases {
		fixtures[i] = namedEvent(t, tag, future(i+1), map[string]int{"VIP": 10, "GA": 10})
		if _, err := testPool.Exec(context.Background(), `
			UPDATE ticket_inventory SET available_quantity = CASE WHEN tier = 'GA' THEN $2::int ELSE 0 END
			WHERE event_id = $1`, fixtures[i].eventID, tc.remaining); err != nil {
			t.Fatal(err)
		}
	}
	empty := namedEvent(t, tag, future(10), nil)

	events, more := list(t, Filter{Query: tag})
	if len(events) != len(cases)+1 || more {
		t.Fatalf("got %d events, more=%v", len(events), more)
	}
	for i, tc := range cases {
		e := events[i]
		if e.ID != fixtures[i].eventID || e.Availability != tc.want || e.MinPriceCents != 1000 || len(e.Tiers) != 2 {
			t.Errorf("%s: got %+v", tc.name, e)
		}
	}
	none := events[len(cases)]
	if none.ID != empty.eventID || none.Availability != AvailabilitySoldOut || none.MinPriceCents != 0 || none.Tiers == nil {
		t.Errorf("event without inventory: got %+v", none)
	}
}

func TestRepositoryGetEvent(t *testing.T) {
	f := newFixture(t, map[string]int{"GA": 30, "VIP": 10, "FRONT_ROW": 20})
	// A started event can still be opened.
	if _, err := testPool.Exec(context.Background(),
		`UPDATE events SET starts_at = now() - interval '1 day' WHERE id = $1`, f.eventID); err != nil {
		t.Fatal(err)
	}

	e, err := newTestService(t).Get(context.Background(), f.eventID)
	if err != nil {
		t.Fatal(err)
	}
	want := []Tier{
		{Tier: "VIP", DisplayName: "VIP", PriceCents: 10000, TotalQuantity: 10, AvailableQuantity: 10},
		{Tier: "FRONT_ROW", DisplayName: "Front Row", PriceCents: 5000, TotalQuantity: 20, AvailableQuantity: 20},
		{Tier: "GA", DisplayName: "General Admission", PriceCents: 1000, TotalQuantity: 30, AvailableQuantity: 30},
	}
	if e.ID != f.eventID || !slices.Equal(e.Tiers, want) {
		t.Fatalf("got %+v", e)
	}

	_, err = newTestService(t).Get(context.Background(), "00000000-0000-0000-0000-000000000000")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("want EVENT_NOT_FOUND, got %v", err)
	}
}

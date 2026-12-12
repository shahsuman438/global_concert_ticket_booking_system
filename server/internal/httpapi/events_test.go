package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"concert-booking/server/internal/booking"
	"concert-booking/server/internal/store"
)

const knownEventID = "4b7f6c1e-8a1d-4c55-9f0e-2a6f3c1d9e10"

// fakeEvents returns canned results and records what it was asked for.
type fakeEvents struct {
	events []store.EventSummary
	more   bool
	event  store.Event
	err    error

	gotFilter   store.EventFilter
	gotID       string
	hadDeadline bool
}

func (f *fakeEvents) ListEvents(ctx context.Context, filter store.EventFilter) ([]store.EventSummary, bool, error) {
	f.gotFilter = filter
	_, f.hadDeadline = ctx.Deadline()
	return f.events, f.more, f.err
}

func (f *fakeEvents) GetEvent(ctx context.Context, id string) (store.Event, error) {
	f.gotID = id
	_, f.hadDeadline = ctx.Deadline()
	return f.event, f.err
}

func get(fe *fakeEvents, target string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	newTestRouter(Deps{Events: fe}).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
	return rec
}

func decodeList(t *testing.T, rec *httptest.ResponseRecorder) (body struct {
	Events     []map[string]any
	NextCursor *string
}) {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d (%s)", rec.Code, rec.Body)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	return body
}

func oneEvent() []store.EventSummary {
	return []store.EventSummary{{
		Event: store.Event{ID: knownEventID, Name: "Show", Venue: "Hall",
			StartsAt: time.Date(2027, 1, 2, 20, 0, 0, 123456000, time.UTC), Tiers: []store.Tier{}},
		MinPriceCents: 1000,
		Availability:  store.AvailabilityFewLeft,
	}}
}

func TestListEventsDefaults(t *testing.T) {
	fe := &fakeEvents{events: oneEvent()}
	rec := get(fe, "/api/events")
	body := decodeList(t, rec)

	if fe.gotFilter.Limit != 20 || fe.gotFilter.Query != "" || fe.gotFilter.After != nil || !fe.hadDeadline {
		t.Fatalf("filter = %+v, deadline = %v", fe.gotFilter, fe.hadDeadline)
	}
	e := body.Events[0]
	if e["id"] != knownEventID || e["minPriceCents"] != 1000.0 || e["availability"] != "few_left" || e["tiers"] == nil {
		t.Fatalf("event = %v", e)
	}
	if body.NextCursor != nil || !strings.Contains(rec.Body.String(), `"nextCursor":null`) {
		t.Fatalf("last page must have a null cursor: %s", rec.Body)
	}
	want := "public, max-age=15, stale-while-revalidate=30, stale-if-error=300"
	if got := rec.Header().Get("Cache-Control"); got != want {
		t.Fatalf("Cache-Control = %q", got)
	}
}

func TestListEventsEmptyIsAnArray(t *testing.T) {
	rec := get(&fakeEvents{}, "/api/events")
	decodeList(t, rec)
	if !strings.Contains(rec.Body.String(), `"events":[]`) {
		t.Fatalf("body = %s", rec.Body)
	}
}

func TestListEventsCursorRoundTrip(t *testing.T) {
	search := url.Values{"q": {" show "}, "startsFrom": {"2027-01-01T00:00:00Z"}, "startsBefore": {"2027-02-01T00:00:00+05:45"}}
	fe := &fakeEvents{events: oneEvent(), more: true}
	first := decodeList(t, get(fe, "/api/events?limit=1&"+search.Encode()))
	if fe.gotFilter.Query != "show" || fe.gotFilter.Limit != 1 ||
		fe.gotFilter.StartsFrom == nil || fe.gotFilter.StartsUntil == nil || first.NextCursor == nil {
		t.Fatalf("filter = %+v, cursor = %v", fe.gotFilter, first.NextCursor)
	}

	// The page size may change between pages; the filters may not.
	search.Set("cursor", *first.NextCursor)
	search.Set("limit", "5")
	decodeList(t, get(fe, "/api/events?"+search.Encode()))
	after := fe.gotFilter.After
	if after == nil || after.ID != knownEventID || !after.StartsAt.Equal(oneEvent()[0].StartsAt) {
		t.Fatalf("after = %+v", after)
	}

	search.Set("q", "other")
	assertError(t, get(fe, "/api/events?"+search.Encode()), http.StatusBadRequest, booking.CodeInvalidRequest)
}

func TestListEventsRejectsBadParameters(t *testing.T) {
	queries := []string{
		"limit=0", "limit=51", "limit=ten", "limit=-1",
		"q=" + strings.Repeat("a", 101), "q=%00", "q=%ff",
		"startsFrom=2027-01-01", "startsBefore=tomorrow",
		"cursor=nonsense", "cursor=" + encodeCursor(cursor{ID: "x"}),
	}
	for _, query := range queries {
		t.Run(query, func(t *testing.T) {
			rec := get(&fakeEvents{}, "/api/events?"+query)
			assertError(t, rec, http.StatusBadRequest, booking.CodeInvalidRequest)
			if rec.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("errors must not be cached")
			}
		})
	}
}

func TestGetEvent(t *testing.T) {
	fe := &fakeEvents{event: store.Event{ID: knownEventID, Name: "Show", Tiers: []store.Tier{}}}
	rec := get(fe, "/api/events/"+strings.ToUpper(knownEventID))

	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"event":{"id":"`+knownEventID) {
		t.Fatalf("got %d %s", rec.Code, rec.Body)
	}
	if fe.gotID != knownEventID || !fe.hadDeadline {
		t.Fatalf("id = %q, deadline = %v", fe.gotID, fe.hadDeadline)
	}
	if got := rec.Header().Get("Cache-Control"); got != "public, max-age=0, s-maxage=2" {
		t.Fatalf("Cache-Control = %q", got)
	}
}

func TestEventReadErrors(t *testing.T) {
	cases := []struct {
		name   string
		target string
		err    error
		status int
		code   string
	}{
		{"malformed id", "/api/events/not-a-uuid", nil, http.StatusNotFound, booking.CodeEventNotFound},
		{"unknown id", "/api/events/" + knownEventID, booking.ErrEventNotFound, http.StatusNotFound, booking.CodeEventNotFound},
		{"detail store error", "/api/events/" + knownEventID, errors.New("boom"), http.StatusInternalServerError, booking.CodeInternal},
		{"list store error", "/api/events", errors.New("boom"), http.StatusInternalServerError, booking.CodeInternal},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := get(&fakeEvents{err: tc.err}, tc.target)
			assertError(t, rec, tc.status, tc.code)
			if rec.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("errors must not be cached")
			}
		})
	}
}

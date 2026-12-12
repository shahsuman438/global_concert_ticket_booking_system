package event_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"concert-booking/server/internal/common"

	. "concert-booking/server/internal/event"
)

const knownEventID = "4b7f6c1e-8a1d-4c55-9f0e-2a6f3c1d9e10"

// fakeService returns canned results and records what it was asked for.
type fakeService struct {
	events []Summary
	more   bool
	event  Event
	err    error

	gotFilter   Filter
	gotID       string
	hadDeadline bool
}

func (f *fakeService) List(ctx context.Context, filter Filter) (Page, error) {
	f.gotFilter = filter
	_, f.hadDeadline = ctx.Deadline()
	return Page{Events: f.events, More: f.more}, f.err
}

func (f *fakeService) Get(ctx context.Context, id string) (Event, error) {
	f.gotID = id
	_, f.hadDeadline = ctx.Deadline()
	return f.event, f.err
}

func get(fs *fakeService, target string) *httptest.ResponseRecorder {
	mux := http.NewServeMux()
	NewController(fs, slog.New(slog.NewTextHandler(io.Discard, nil))).Register(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
	return rec
}

func assertError(t *testing.T, rec *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	if rec.Code != status || !strings.Contains(rec.Body.String(), `"code":"`+code+`"`) {
		t.Fatalf("got %d %s, want %d %s", rec.Code, rec.Body, status, code)
	}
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

func oneEvent() []Summary {
	return []Summary{{
		Event: Event{ID: knownEventID, Name: "Show", Venue: "Hall",
			StartsAt: time.Date(2027, 1, 2, 20, 0, 0, 123456000, time.UTC), Tiers: []Tier{}},
		MinPriceCents: 1000,
		Availability:  AvailabilityFewLeft,
	}}
}

func TestListEventsDefaults(t *testing.T) {
	fe := &fakeService{events: oneEvent()}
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
	rec := get(&fakeService{}, "/api/events")
	decodeList(t, rec)
	if !strings.Contains(rec.Body.String(), `"events":[]`) {
		t.Fatalf("body = %s", rec.Body)
	}
}

func TestListEventsCursorRoundTrip(t *testing.T) {
	search := url.Values{"q": {" show "}, "startsFrom": {"2027-01-01T00:00:00Z"}, "startsBefore": {"2027-02-01T00:00:00+05:45"}}
	fe := &fakeService{events: oneEvent(), more: true}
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
	assertError(t, get(fe, "/api/events?"+search.Encode()), http.StatusBadRequest, common.CodeInvalidRequest)
}

func TestListEventsRejectsBadParameters(t *testing.T) {
	queries := []string{
		"limit=0", "limit=51", "limit=ten", "limit=-1",
		"q=" + strings.Repeat("a", 101), "q=%00", "q=%ff",
		"startsFrom=2027-01-01", "startsBefore=tomorrow",
		"cursor=nonsense", "cursor=eyJpIjoieCJ9", // {"i":"x"}: no start time
	}
	for _, query := range queries {
		t.Run(query, func(t *testing.T) {
			rec := get(&fakeService{}, "/api/events?"+query)
			assertError(t, rec, http.StatusBadRequest, common.CodeInvalidRequest)
			if rec.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("errors must not be cached")
			}
		})
	}
}

func TestGetEvent(t *testing.T) {
	fe := &fakeService{event: Event{ID: knownEventID, Name: "Show", Tiers: []Tier{}}}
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
		{"malformed id", "/api/events/not-a-uuid", nil, http.StatusNotFound, common.CodeEventNotFound},
		{"unknown id", "/api/events/" + knownEventID, ErrNotFound, http.StatusNotFound, common.CodeEventNotFound},
		{"detail store error", "/api/events/" + knownEventID, errors.New("boom"), http.StatusInternalServerError, common.CodeInternal},
		{"list store error", "/api/events", errors.New("boom"), http.StatusInternalServerError, common.CodeInternal},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := get(&fakeService{err: tc.err}, tc.target)
			assertError(t, rec, tc.status, tc.code)
			if rec.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("errors must not be cached")
			}
		})
	}
}

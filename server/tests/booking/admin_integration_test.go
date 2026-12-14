package booking_test

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"concert-booking/server/internal/booking"
	"concert-booking/server/internal/httpapi"
	"concert-booking/server/tests/testdb"

	. "concert-booking/server/internal/booking"
)

const testAdminKey = "booking-test-admin-key"

// Paging newest first neither repeats nor skips a booking while new ones
// arrive between pages: they are newer than the cursor, so they never appear.
func TestSearchPagesStayStableWhileBookingsArrive(t *testing.T) {
	f := newFixture(t, map[string]int{"GA": 100})
	for i := range 7 {
		if _, err := f.book(t, f.request("GA", 1, fmt.Sprintf("before-%d", i))); err != nil {
			t.Fatal(err)
		}
	}
	admin := NewAdminService(NewAdminRepository(f.Pool))
	ctx := context.Background()

	seen := map[string]bool{}
	filter := SearchFilter{EventID: f.eventID, Limit: 3}
	for page := 0; ; page++ {
		res, err := admin.Search(ctx, filter)
		if err != nil {
			t.Fatal(err)
		}
		for _, b := range res.Bookings {
			if seen[b.ID] {
				t.Fatalf("booking %s repeated", b.ID)
			}
			seen[b.ID] = true
			if b.TicketCount != 1 || len(b.Items) != 1 || b.Items[0].DisplayName != "General Admission" {
				t.Fatalf("booking = %+v", b)
			}
		}
		if _, err := f.book(t, f.request("GA", 1, fmt.Sprintf("during-%d", page))); err != nil {
			t.Fatal(err)
		}
		if !res.More {
			break
		}
		last := res.Bookings[len(res.Bookings)-1]
		filter.After = &SearchPosition{CreatedAt: last.CreatedAt, ID: last.ID}
	}
	if len(seen) != 7 {
		t.Fatalf("saw %d bookings, want 7", len(seen))
	}
}

// A searched email reaches no log line and no URL; the response may hold it.
func TestSearchedEmailIsNotLogged(t *testing.T) {
	f := testdb.NewFixture(t, map[string]int{"GA": 2})
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	router := httpapi.NewRouter(httpapi.Deps{
		Logger:        logger,
		AdminLoginKey: testAdminKey,
		Controllers: []httpapi.Controller{
			booking.NewController(booking.NewService(booking.NewRepository(f.Pool), booking.LocalSimulator{}), logger),
		},
		AdminControllers: []httpapi.Controller{
			booking.NewAdminController(booking.NewAdminService(booking.NewAdminRepository(f.Pool)), logger),
		},
	})

	const email = "searched.private@example.com"
	req := httptest.NewRequest(http.MethodPost, "/api/bookings", strings.NewReader(fmt.Sprintf(
		`{"eventId":%q,"items":[{"tier":"GA","quantity":1}],"mockUserId":%q,"email":%q}`, f.EventID, f.UserID, email)))
	req.Header.Set("Idempotency-Key", "k1")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("booking: %d %s", rec.Code, rec.Body)
	}

	for _, query := range []string{"searched.private", email, "x"} {
		req := httptest.NewRequest(http.MethodPost, "/api/admin/bookings/search",
			strings.NewReader(fmt.Sprintf(`{"eventId":%q,"query":%q}`, f.EventID, query)))
		req.Header.Set("Authorization", "Bearer "+testAdminKey)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if query == "x" {
			if rec.Code != http.StatusBadRequest || strings.Contains(rec.Body.String(), `"x"`) {
				t.Fatalf("short query: %d %s", rec.Code, rec.Body)
			}
			continue
		}
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), email) {
			t.Fatalf("search %q: %d %s", query, rec.Code, rec.Body)
		}
		if rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("search results must not be cached")
		}
	}
	if logs.Len() == 0 || strings.Contains(logs.String(), "searched.private") || strings.Contains(logs.String(), testAdminKey) {
		t.Errorf("logs are empty or hold the email or login key:\n%s", logs.String())
	}
}

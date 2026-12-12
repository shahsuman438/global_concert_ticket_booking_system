package booking_test

import (
	"bytes"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"concert-booking/server/internal/booking"
	"concert-booking/server/internal/httpapi"
	"concert-booking/server/tests/testdb"
)

// The customer's email never reaches a log line or a response body, whether
// the booking succeeds or fails.
func TestEmailIsNotLoggedOrEchoed(t *testing.T) {
	f := testdb.NewFixture(t, map[string]int{"GA": 2})
	eventID, userID := f.EventID, f.UserID
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	service := booking.NewService(booking.NewRepository(f.Pool), booking.LocalSimulator{})
	router := httpapi.NewRouter(httpapi.Deps{
		Logger:      logger,
		Controllers: []httpapi.Controller{booking.NewController(service, logger)},
	})

	const email = "fan.private@example.com"
	body := func(quantity int, address string) string {
		return fmt.Sprintf(`{"eventId":%q,"items":[{"tier":"GA","quantity":%d}],"mockUserId":%q,"email":%q}`,
			eventID, quantity, userID, address)
	}
	cases := []struct {
		name, key, body string
		want            int
	}{
		{"booked", "k1", body(1, email), http.StatusCreated},
		{"replayed", "k1", body(1, email), http.StatusCreated},
		{"key reused", "k1", body(2, email), http.StatusUnprocessableEntity},
		{"not enough tickets", "k2", body(5, email), http.StatusConflict},
		{"invalid address", "k3", body(1, "Fan <"+email+">"), http.StatusBadRequest},
	}
	for _, tc := range cases {
		req := httptest.NewRequest(http.MethodPost, "/api/bookings", strings.NewReader(tc.body))
		req.Header.Set("Idempotency-Key", tc.key)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != tc.want {
			t.Fatalf("%s: status %d, want %d (%s)", tc.name, rec.Code, tc.want, rec.Body)
		}
		if strings.Contains(rec.Body.String(), email) {
			t.Errorf("%s: response contains the email: %s", tc.name, rec.Body)
		}
	}
	if logs.Len() == 0 || strings.Contains(logs.String(), email) {
		t.Errorf("logs are empty or contain the email:\n%s", logs.String())
	}
}

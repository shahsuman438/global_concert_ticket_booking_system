package httpapi

import (
	"net/http"
	"strings"
	"testing"

	"concert-booking/server/internal/booking"
)

const itemsBody = `{"eventId":"4b7f6c1e-8a1d-4c55-9f0e-2a6f3c1d9e10","items":[{"tier":"VIP","quantity":5},{"tier":"FRONT_ROW","quantity":3}],"mockUserId":"demo-user","email":"fan@Example.com"}`

func TestCreateBookingPassesItemsAndEmail(t *testing.T) {
	fb := &fakeBooker{result: booking.Result{Status: http.StatusCreated, Body: []byte(`{}`)}}
	rec := postBooking(t, newTestRouter(Deps{Bookings: fb}), itemsBody, "key-1")

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d (%s)", rec.Code, rec.Body)
	}
	if len(fb.gotReq.Items) != 2 || fb.gotReq.Email != "fan@example.com" {
		t.Fatalf("unexpected request passed to booker: %+v", fb.gotReq)
	}
}

func TestCreateBookingRejectsBadItemsAndEmail(t *testing.T) {
	bodies := map[string]string{
		"both forms":    strings.Replace(itemsBody, `"items"`, `"tier":"GA","quantity":1,"items"`, 1),
		"empty items":   `{"eventId":"4b7f6c1e-8a1d-4c55-9f0e-2a6f3c1d9e10","items":[],"mockUserId":"u"}`,
		"total over 10": strings.Replace(itemsBody, `"quantity":3`, `"quantity":6`, 1),
		"bad email":     strings.Replace(itemsBody, `fan@Example.com`, `fan`, 1),
	}
	for name, body := range bodies {
		t.Run(name, func(t *testing.T) {
			fb := &fakeBooker{}
			rec := postBooking(t, newTestRouter(Deps{Bookings: fb}), body, "key-1")
			assertError(t, rec, http.StatusBadRequest, booking.CodeInvalidRequest)
			if fb.calls != 0 {
				t.Fatal("booker must not be called for invalid input")
			}
		})
	}
}

func TestShortageDetailsAreSent(t *testing.T) {
	fb := &fakeBooker{err: booking.InsufficientInventory(booking.Shortage{Tier: "VIP", Available: 0})}
	rec := postBooking(t, newTestRouter(Deps{Bookings: fb}), itemsBody, "key-1")

	assertError(t, rec, http.StatusConflict, booking.CodeInsufficientInventory)
	if !strings.Contains(rec.Body.String(), `"details":[{"tier":"VIP","available":0}]`) {
		t.Fatalf("body = %s", rec.Body)
	}
}

func TestServiceBusyAsksForARetry(t *testing.T) {
	rec := postBooking(t, newTestRouter(Deps{Bookings: &fakeBooker{err: booking.ErrServiceBusy}}), itemsBody, "key-1")

	assertError(t, rec, http.StatusServiceUnavailable, booking.CodeServiceBusy)
	if rec.Header().Get("Retry-After") == "" {
		t.Fatal("missing Retry-After header")
	}
}

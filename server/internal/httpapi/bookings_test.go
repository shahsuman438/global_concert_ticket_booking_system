package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"concert-booking/server/internal/booking"
)

const validBody = `{"eventId":"4b7f6c1e-8a1d-4c55-9f0e-2a6f3c1d9e10","tier":"VIP","quantity":2,"mockUserId":"demo-user"}`

// fakeBooker records the request it was given and returns a canned result.
type fakeBooker struct {
	calls  int
	gotReq booking.Request
	result booking.Result
	err    error
}

func (f *fakeBooker) Book(_ context.Context, req booking.Request, _ booking.PaymentSimulator) (booking.Result, error) {
	f.calls++
	f.gotReq = req
	return f.result, f.err
}

func postBooking(t *testing.T, router http.Handler, body, key string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/bookings", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func assertError(t *testing.T, rec *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status = %d, want %d (body %s)", rec.Code, status, rec.Body)
	}
	var body struct {
		Error struct{ Code, Message string } `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("body is not JSON: %v", err)
	}
	if body.Error.Code != code || body.Error.Message == "" {
		t.Fatalf("error = %+v, want code %s with a message", body.Error, code)
	}
}

func TestCreateBookingSuccessWritesStoredBody(t *testing.T) {
	fb := &fakeBooker{result: booking.Result{Status: http.StatusCreated, Body: []byte(`{"booking":{"id":"b1"}}`)}}
	router := newTestRouter(Deps{Bookings: fb})

	rec := postBooking(t, router, validBody, "key-1")

	if rec.Code != http.StatusCreated || rec.Body.String() != `{"booking":{"id":"b1"}}` {
		t.Fatalf("got %d %s", rec.Code, rec.Body)
	}
	if rec.Header().Get("Idempotent-Replayed") != "" {
		t.Fatal("first response must not be marked as replayed")
	}
	if fb.gotReq.IdempotencyKey != "key-1" || fb.gotReq.Quantity != 2 || fb.gotReq.Tier != "VIP" {
		t.Fatalf("unexpected request passed to booker: %+v", fb.gotReq)
	}
}

func TestCreateBookingReplaySetsHeader(t *testing.T) {
	fb := &fakeBooker{result: booking.Result{Status: http.StatusPaymentRequired, Body: []byte(`{}`), Replayed: true}}
	rec := postBooking(t, newTestRouter(Deps{Bookings: fb}), validBody, "key-1")

	if rec.Code != http.StatusPaymentRequired {
		t.Fatalf("replay must keep the original status, got %d", rec.Code)
	}
	if rec.Header().Get("Idempotent-Replayed") != "true" {
		t.Fatal("missing Idempotent-Replayed header")
	}
}

func TestCreateBookingIgnoresClientPrice(t *testing.T) {
	fb := &fakeBooker{result: booking.Result{Status: http.StatusCreated, Body: []byte(`{}`)}}
	body := `{"eventId":"4b7f6c1e-8a1d-4c55-9f0e-2a6f3c1d9e10","tier":"VIP","quantity":1,"mockUserId":"u","priceCents":1,"totalPriceCents":1}`

	rec := postBooking(t, newTestRouter(Deps{Bookings: fb}), body, "key-1")

	if rec.Code != http.StatusCreated || fb.calls != 1 {
		t.Fatalf("unknown price fields should be ignored, got %d", rec.Code)
	}
}

func TestCreateBookingRejectsBadInput(t *testing.T) {
	cases := []struct {
		name string
		body string
		key  string
		code string
	}{
		{"malformed json", `{"eventId":`, "k", booking.CodeInvalidRequest},
		{"not an object", `[1,2]`, "k", booking.CodeInvalidRequest},
		{"trailing data", validBody + `{}`, "k", booking.CodeInvalidRequest},
		{"fractional quantity", strings.Replace(validBody, `"quantity":2`, `"quantity":2.5`, 1), "k", booking.CodeInvalidRequest},
		{"string quantity", strings.Replace(validBody, `"quantity":2`, `"quantity":"2"`, 1), "k", booking.CodeInvalidRequest},
		{"missing quantity", strings.Replace(validBody, `"quantity":2,`, ``, 1), "k", booking.CodeInvalidRequest},
		{"quantity too large", strings.Replace(validBody, `"quantity":2`, `"quantity":11`, 1), "k", booking.CodeInvalidRequest},
		{"unknown tier", strings.Replace(validBody, `"VIP"`, `"BALCONY"`, 1), "k", booking.CodeInvalidRequest},
		{"missing key", validBody, "", booking.CodeMissingIdempotencyKey},
		{"key too long", validBody, strings.Repeat("k", 256), booking.CodeInvalidIdempotencyKey},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fb := &fakeBooker{}
			rec := postBooking(t, newTestRouter(Deps{Bookings: fb}), tc.body, tc.key)
			assertError(t, rec, http.StatusBadRequest, tc.code)
			if fb.calls != 0 {
				t.Fatal("booker must not be called for invalid input")
			}
		})
	}
}

func TestCreateBookingMapsDomainErrors(t *testing.T) {
	cases := []struct {
		err    error
		status int
		code   string
	}{
		{booking.ErrEventNotFound, http.StatusNotFound, booking.CodeEventNotFound},
		{booking.InsufficientInventory(booking.Shortage{Tier: "VIP", Available: 1}), http.StatusConflict, booking.CodeInsufficientInventory},
		{booking.ErrIdempotencyKeyReused, http.StatusUnprocessableEntity, booking.CodeIdempotencyKeyReused},
		{errors.New("connection reset"), http.StatusInternalServerError, booking.CodeInternal},
	}
	for _, tc := range cases {
		t.Run(tc.code, func(t *testing.T) {
			rec := postBooking(t, newTestRouter(Deps{Bookings: &fakeBooker{err: tc.err}}), validBody, "k")
			assertError(t, rec, tc.status, tc.code)
		})
	}
}

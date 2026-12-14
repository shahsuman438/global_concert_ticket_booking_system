package booking_test

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"concert-booking/server/internal/common"

	"concert-booking/server/internal/tier"

	. "concert-booking/server/internal/booking"
)

const testEventID = "4b7f6c1e-8a1d-4c55-9f0e-2a6f3c1d9e10"

func validRequest() Request {
	return Request{
		EventID:        testEventID,
		Tier:           "VIP",
		Quantity:       2,
		MockUserID:     "demo-user",
		IdempotencyKey: "key-1",
	}
}

func TestValidate(t *testing.T) {
	cases := []struct {
		name     string
		mutate   func(*Request)
		wantCode string // empty means valid
	}{
		{"valid", func(*Request) {}, ""},
		{"quantity 0", func(r *Request) { r.Quantity = 0 }, CodeInvalidRequest},
		{"quantity negative", func(r *Request) { r.Quantity = -1 }, CodeInvalidRequest},
		{"quantity 1", func(r *Request) { r.Quantity = 1 }, ""},
		{"quantity 10", func(r *Request) { r.Quantity = 10 }, ""},
		{"quantity 11", func(r *Request) { r.Quantity = 11 }, CodeInvalidRequest},
		{"custom category code", func(r *Request) { r.Tier = "BALCONY_LEFT" }, ""},
		{"code with space", func(r *Request) { r.Tier = "BALCONY LEFT" }, CodeInvalidRequest},
		{"code 32 chars", func(r *Request) { r.Tier = strings.Repeat("A", 32) }, ""},
		{"code 33 chars", func(r *Request) { r.Tier = strings.Repeat("A", 33) }, CodeInvalidRequest},
		{"lowercase tier", func(r *Request) { r.Tier = "vip" }, CodeInvalidRequest},
		{"each tier FRONT_ROW", func(r *Request) { r.Tier = "FRONT_ROW" }, ""},
		{"each tier GA", func(r *Request) { r.Tier = "GA" }, ""},
		{"bad event id", func(r *Request) { r.EventID = "event-1" }, CodeInvalidRequest},
		{"empty event id", func(r *Request) { r.EventID = "" }, CodeInvalidRequest},
		{"empty user", func(r *Request) { r.MockUserID = "" }, CodeInvalidRequest},
		{"user 64 chars", func(r *Request) { r.MockUserID = strings.Repeat("u", 64) }, ""},
		{"user 65 chars", func(r *Request) { r.MockUserID = strings.Repeat("u", 65) }, CodeInvalidRequest},
		{"missing key", func(r *Request) { r.IdempotencyKey = "" }, CodeMissingIdempotencyKey},
		{"key 255 chars", func(r *Request) { r.IdempotencyKey = strings.Repeat("k", 255) }, ""},
		{"key 256 chars", func(r *Request) { r.IdempotencyKey = strings.Repeat("k", 256) }, CodeInvalidIdempotencyKey},
		{"key non-ascii", func(r *Request) { r.IdempotencyKey = "kéy" }, CodeInvalidIdempotencyKey},
		{"key control char", func(r *Request) { r.IdempotencyKey = "key\n" }, CodeInvalidIdempotencyKey},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := validRequest()
			tc.mutate(&r)
			r.Normalize()
			err := r.Validate()
			if tc.wantCode == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			var de *Error
			if !errors.As(err, &de) {
				t.Fatalf("want *Error with code %s, got %v", tc.wantCode, err)
			}
			if de.Code != tc.wantCode || de.Kind != common.KindInvalid {
				t.Fatalf("got %s/%d, want %s as invalid input", de.Code, de.Kind, tc.wantCode)
			}
		})
	}
}

func TestNormalize(t *testing.T) {
	r := Request{EventID: "  " + strings.ToUpper(testEventID) + " ", Tier: " GA ", MockUserID: " u ", IdempotencyKey: " k "}
	r.Normalize()
	if r.EventID != testEventID || r.Tier != "GA" || r.MockUserID != "u" {
		t.Fatalf("unexpected normalized request: %+v", r)
	}
	if r.IdempotencyKey != " k " {
		t.Fatalf("idempotency key must be used exactly as sent, got %q", r.IdempotencyKey)
	}
}

func TestHash(t *testing.T) {
	base := validRequest()
	if base.Hash() != validRequest().Hash() {
		t.Fatal("hash is not stable")
	}

	// The key and user are not part of the hash.
	other := validRequest()
	other.IdempotencyKey, other.MockUserID = "other", "other"
	if other.Hash() != base.Hash() {
		t.Fatal("hash must not depend on key or user")
	}

	changes := map[string]func(*Request){
		"event":    func(r *Request) { r.EventID = "00000000-0000-0000-0000-000000000000" },
		"tier":     func(r *Request) { r.Tier = "GA" },
		"quantity": func(r *Request) { r.Quantity = 3 },
		"simulate": func(r *Request) { r.SimulatePaymentFailure = true },
	}
	for name, mutate := range changes {
		r := validRequest()
		mutate(&r)
		if r.Hash() == base.Hash() {
			t.Errorf("hash did not change when %s changed", name)
		}
	}
}

func TestTierPrices(t *testing.T) {
	want := map[string]int{"VIP": 10000, "FRONT_ROW": 5000, "GA": 1000}
	for code, price := range want {
		info, ok := tier.Lookup(code)
		if !ok || info.PriceCents != price {
			t.Errorf("tier %s: got %+v, want price %d", code, info, price)
		}
	}
	if len(tier.All) != len(want) {
		t.Errorf("got %d tiers, want %d", len(tier.All), len(want))
	}
}

func TestErrorStatusMapping(t *testing.T) {
	cases := []struct {
		err  *Error
		want int
	}{
		{InvalidRequest("x"), http.StatusBadRequest},
		{ErrEventNotFound, http.StatusNotFound},
		{ErrInsufficientInventory, http.StatusConflict},
		{InsufficientInventory(Shortage{Tier: "VIP", Available: 1}), http.StatusConflict},
		{ErrEventClosed, http.StatusConflict},
		{ErrServiceBusy, http.StatusServiceUnavailable},
		{ErrIdempotencyKeyReused, http.StatusUnprocessableEntity},
	}
	for _, tc := range cases {
		if got := common.StatusOf(tc.err.Kind); got != tc.want {
			t.Errorf("%s: status %d, want %d", tc.err.Code, got, tc.want)
		}
	}
	if !errors.Is(InsufficientInventory(Shortage{Tier: "GA", Available: 0}), ErrInsufficientInventory) {
		t.Error("InsufficientInventory should match ErrInsufficientInventory")
	}
}

func TestInsufficientInventoryMessage(t *testing.T) {
	cases := map[int]string{
		0: "General Admission tickets are sold out.",
		1: "Only 1 General Admission ticket remains.",
		3: "Only 3 General Admission tickets remain.",
	}
	for n, want := range cases {
		if got := InsufficientInventory(Shortage{Tier: "GA", Available: n}).Message; got != want {
			t.Errorf("available=%d: got %q, want %q", n, got, want)
		}
	}
}

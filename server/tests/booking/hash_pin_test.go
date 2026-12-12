package booking_test

import (
	"testing"

	. "concert-booking/server/internal/booking"
)

// Stored idempotency records hold these hashes, so they must never change.
func TestHashIsStable(t *testing.T) {
	const id = "4b7f6c1e-8a1d-4c55-9f0e-2a6f3c1d9e10"
	cases := []struct {
		name string
		req  Request
		want string
	}{
		{"legacy", Request{EventID: id, Tier: "VIP", Quantity: 2}, "faa1ba54ddf643007b0b560c5fcd2df1be6efad81848a0e18dcffc44a99054fe"},
		{"one item", Request{EventID: id, Items: []Item{{Tier: "VIP", Quantity: 2}}}, "faa1ba54ddf643007b0b560c5fcd2df1be6efad81848a0e18dcffc44a99054fe"},
		{"two items", Request{EventID: id, Items: []Item{{Tier: "GA", Quantity: 1}, {Tier: "VIP", Quantity: 2}}}, "1e96243c8d2419a34cf2ca1caa9ab4dd41b971f940f6f0e2dea238907d8bd64d"},
		{"email and failure", Request{EventID: id, Items: []Item{{Tier: "GA", Quantity: 1}, {Tier: "VIP", Quantity: 2}},
			Email: "fan@example.com", SimulatePaymentFailure: true}, "a7e24371849687007cc7d9d093fe48c6688ff7f83e7cb79a18e2aa7160233f02"},
	}
	for _, tc := range cases {
		if got := tc.req.Hash(); got != tc.want {
			t.Errorf("%s: hash = %s, want %s", tc.name, got, tc.want)
		}
	}
}

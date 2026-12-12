package booking_test

import (
	"errors"
	"strings"
	"testing"

	. "concert-booking/server/internal/booking"
)

func itemsRequest(items ...Item) Request {
	r := validRequest()
	r.Tier, r.Quantity = "", 0
	r.Items = items
	return r
}

func TestValidateItemsAndEmail(t *testing.T) {
	vip, ga := Item{Tier: "VIP", Quantity: 5}, Item{Tier: "GA", Quantity: 5}
	withBothForms := validRequest()
	withBothForms.Items = []Item{ga}

	cases := []struct {
		name  string
		req   Request
		email string
		valid bool
	}{
		{"one item", itemsRequest(vip), "", true},
		{"total 10", itemsRequest(vip, ga), "", true},
		{"total 11", itemsRequest(vip, Item{Tier: "GA", Quantity: 6}), "", false},
		{"empty items", itemsRequest([]Item{}...), "", false},
		{"four items", itemsRequest(Item{Tier: "VIP", Quantity: 1}, Item{Tier: "GA", Quantity: 1}, Item{Tier: "FRONT_ROW", Quantity: 1}, Item{Tier: "VIP", Quantity: 1}), "", false},
		{"repeated tier", itemsRequest(Item{Tier: "VIP", Quantity: 1}, Item{Tier: "VIP", Quantity: 1}), "", false},
		{"zero quantity", itemsRequest(vip, Item{Tier: "GA", Quantity: 0}), "", false},
		{"unknown tier", itemsRequest(Item{Tier: "BALCONY", Quantity: 1}), "", false},
		{"items and tier", withBothForms, "", false},
		{"email", validRequest(), "fan+tickets@mail.example.com", true},
		{"email 254", validRequest(), strings.Repeat("a", 64) + "@" + strings.Repeat("b", 185) + ".com", true},
		{"email 255", validRequest(), strings.Repeat("a", 64) + "@" + strings.Repeat("b", 186) + ".com", false},
		{"no at", validRequest(), "fan.example.com", false},
		{"no dot in domain", validRequest(), "fan@localhost", false},
		{"trailing dot", validRequest(), "fan@example.", false},
		{"display name", validRequest(), "Fan <fan@example.com>", false},
		{"two addresses", validRequest(), "a@example.com, b@example.com", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := tc.req
			r.Email = tc.email
			r.Normalize()
			err := r.Validate()
			if tc.valid {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			var de *Error
			if !errors.As(err, &de) || de.Code != CodeInvalidRequest {
				t.Fatalf("want INVALID_REQUEST, got %v", err)
			}
			if tc.email != "" && strings.Contains(de.Message, tc.email) {
				t.Fatal("error message must not contain the email")
			}
		})
	}
}

func TestNormalizeEmailLowercasesOnlyTheDomain(t *testing.T) {
	r := validRequest()
	r.Email = "  Fan.Name@Example.COM "
	r.Normalize()
	if r.Email != "Fan.Name@example.com" {
		t.Fatalf("email = %q", r.Email)
	}
}

func TestHashItems(t *testing.T) {
	// SHA-256 of "<eventId>|VIP|2|false", as computed by the previous release.
	// Changing it would break retries that are in flight during a deployment.
	const previous = "faa1ba54ddf643007b0b560c5fcd2df1be6efad81848a0e18dcffc44a99054fe"
	if got := validRequest().Hash(); got != previous {
		t.Fatalf("legacy hash = %s", got)
	}
	if got := itemsRequest(Item{Tier: "VIP", Quantity: 2}).Hash(); got != previous {
		t.Fatalf("one-item hash = %s", got)
	}

	a, b := itemsRequest(Item{Tier: "VIP", Quantity: 2}, Item{Tier: "GA", Quantity: 1}), itemsRequest(Item{Tier: "GA", Quantity: 1}, Item{Tier: "VIP", Quantity: 2})
	if a.Hash() != b.Hash() {
		t.Fatal("hash must not depend on item order")
	}
	if a.Hash() == itemsRequest(Item{Tier: "VIP", Quantity: 2}, Item{Tier: "GA", Quantity: 2}).Hash() {
		t.Fatal("hash did not change with a quantity")
	}
	b.Email = "fan@example.com"
	if a.Hash() == b.Hash() {
		t.Fatal("hash did not change with the email")
	}
}

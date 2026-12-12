// Package booking holds the booking domain: tiers, request validation,
// request hashing, payment simulation and domain errors.
package booking

// TierInfo describes one ticket tier. PriceCents is the reference price used to
// seed the database; at booking time the price stored in ticket_inventory is
// the authority.
type TierInfo struct {
	Code        string
	DisplayName string
	PriceCents  int
}

// Tiers lists every supported tier, highest price first.
var Tiers = []TierInfo{
	{Code: "VIP", DisplayName: "VIP", PriceCents: 10000},
	{Code: "FRONT_ROW", DisplayName: "Front Row", PriceCents: 5000},
	{Code: "GA", DisplayName: "General Admission", PriceCents: 1000},
}

// LookupTier returns the tier with the given code.
func LookupTier(code string) (TierInfo, bool) {
	for _, t := range Tiers {
		if t.Code == code {
			return t, true
		}
	}
	return TierInfo{}, false
}

// DisplayName returns the human-readable tier name, or the code if unknown.
func DisplayName(code string) string {
	if t, ok := LookupTier(code); ok {
		return t.DisplayName
	}
	return code
}

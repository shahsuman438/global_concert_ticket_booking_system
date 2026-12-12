// Package tier lists the ticket tiers. It imports no other internal package.
package tier

// Info describes one ticket tier. PriceCents is the reference price used to
// seed the database; at booking time the price stored in ticket_inventory is
// the authority.
type Info struct {
	Code        string
	DisplayName string
	PriceCents  int
}

// All lists every supported tier, highest price first.
var All = []Info{
	{Code: "VIP", DisplayName: "VIP", PriceCents: 10000},
	{Code: "FRONT_ROW", DisplayName: "Front Row", PriceCents: 5000},
	{Code: "GA", DisplayName: "General Admission", PriceCents: 1000},
}

// Lookup returns the tier with the given code.
func Lookup(code string) (Info, bool) {
	for _, t := range All {
		if t.Code == code {
			return t, true
		}
	}
	return Info{}, false
}

// DisplayName returns the human-readable tier name, or the code if unknown.
func DisplayName(code string) string {
	if t, ok := Lookup(code); ok {
		return t.DisplayName
	}
	return code
}

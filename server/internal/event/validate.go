package event

import (
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"concert-booking/server/internal/common"
)

// Limits of a new event (spec 05 A2).
const (
	MaxNameLength         = 200
	MaxCategoryNameLength = 40
	MinCategories         = 1
	MaxCategories         = 10
	MaxCategoryQuantity   = 100_000
	MaxPriceCents         = 1_000_000 // $10,000.00
	MaxCodeLength         = 32
	MaxTimeZoneLength     = 64
	// MaxLeadTime is how far ahead an event may start.
	MaxLeadTime = 2 * 365 * 24 * time.Hour

	localTimeLayout = "2006-01-02T15:04"
)

// Normalize trims the request's text fields and lowercases the ID.
func (r *CreateRequest) Normalize() {
	r.ID = strings.ToLower(strings.TrimSpace(r.ID))
	r.Name = strings.TrimSpace(r.Name)
	r.Venue = strings.TrimSpace(r.Venue)
	r.StartsAtLocal = strings.TrimSpace(r.StartsAtLocal)
	r.TimeZone = strings.TrimSpace(r.TimeZone)
	for i := range r.Categories {
		r.Categories[i].Name = strings.TrimSpace(r.Categories[i].Name)
	}
}

// Validate checks a normalized request and turns it into the event to store.
// now is the current time, against which the start time is checked.
func (r CreateRequest) Validate(now time.Time) (NewEvent, error) {
	if !common.IsUUID(r.ID) {
		return NewEvent{}, invalid("id must be a UUID.")
	}
	if !validText(r.Name, MaxNameLength) {
		return NewEvent{}, invalid("name must be 1-%d characters.", MaxNameLength)
	}
	if !validText(r.Venue, MaxNameLength) {
		return NewEvent{}, invalid("venue must be 1-%d characters.", MaxNameLength)
	}
	loc, err := loadTimeZone(r.TimeZone)
	if err != nil {
		return NewEvent{}, err
	}
	startsAt, err := ParseLocalTime(r.StartsAtLocal, loc)
	if err != nil {
		return NewEvent{}, err
	}
	if !startsAt.After(now) {
		return NewEvent{}, invalid("The event must start in the future.")
	}
	if startsAt.After(now.Add(MaxLeadTime)) {
		return NewEvent{}, invalid("The event must start within two years.")
	}
	categories, err := r.validateCategories()
	if err != nil {
		return NewEvent{}, err
	}
	return NewEvent{
		ID: r.ID, Name: r.Name, Venue: r.Venue,
		StartsAt: startsAt, TimeZone: r.TimeZone, Categories: categories,
	}, nil
}

func (r CreateRequest) validateCategories() ([]NewCategory, error) {
	if len(r.Categories) < MinCategories || len(r.Categories) > MaxCategories {
		return nil, invalid("categories must list %d-%d ticket categories.", MinCategories, MaxCategories)
	}
	names := map[string]bool{}
	codes := map[string]bool{}
	out := make([]NewCategory, len(r.Categories))
	for i, c := range r.Categories {
		n := i + 1
		if !validText(c.Name, MaxCategoryNameLength) {
			return nil, invalid("Category %d: name must be 1-%d characters.", n, MaxCategoryNameLength)
		}
		key := strings.ToLower(c.Name)
		if names[key] {
			return nil, invalid("Category %d: the name %q is already used in this event.", n, c.Name)
		}
		names[key] = true
		if c.Quantity < 1 || c.Quantity > MaxCategoryQuantity {
			return nil, invalid("Category %d: quantity must be from 1 to %d.", n, MaxCategoryQuantity)
		}
		if c.PriceCents < 1 || c.PriceCents > MaxPriceCents {
			return nil, invalid("Category %d: price must be from $0.01 to $10,000.00.", n)
		}
		code := uniqueCode(CategoryCode(c.Name), codes)
		codes[code] = true
		out[i] = NewCategory{Code: code, Name: c.Name, Quantity: c.Quantity, PriceCents: c.PriceCents}
	}
	return out, nil
}

// CategoryCode derives a category's code from its name: capital letters and
// digits, with every other run of characters turned into one underscore. A
// name with no letters or digits gives "CATEGORY".
func CategoryCode(name string) string {
	var b strings.Builder
	gap := false
	for _, r := range strings.ToUpper(name) {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			if gap && b.Len() > 0 {
				b.WriteByte('_')
			}
			gap = false
			b.WriteRune(r)
			continue
		}
		gap = true
	}
	code := b.String()
	if len(code) > MaxCodeLength {
		code = strings.TrimRight(code[:MaxCodeLength], "_")
	}
	if code == "" {
		return "CATEGORY"
	}
	return code
}

// uniqueCode adds _2, _3, … to a code already in use, shortening it to keep
// within MaxCodeLength.
func uniqueCode(code string, used map[string]bool) string {
	if !used[code] {
		return code
	}
	for n := 2; ; n++ {
		suffix := fmt.Sprintf("_%d", n)
		base := code
		if len(base)+len(suffix) > MaxCodeLength {
			base = strings.TrimRight(base[:MaxCodeLength-len(suffix)], "_")
		}
		if candidate := base + suffix; !used[candidate] {
			return candidate
		}
	}
}

func loadTimeZone(name string) (*time.Location, error) {
	bad := invalid("timeZone must be an IANA time zone name, such as America/New_York.")
	// "" and "Local" are accepted by LoadLocation but name no real place.
	if name == "" || name == "Local" || len(name) > MaxTimeZoneLength {
		return nil, bad
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil, bad
	}
	return loc, nil
}

// ParseLocalTime reads a wall-clock time ("2027-03-14T20:00") at a place. A
// time that the place skips when its clocks go forward is an error. A time it
// passes twice, when they go back, is the earlier of the two.
func ParseLocalTime(s string, loc *time.Location) (time.Time, error) {
	t, err := time.ParseInLocation(localTimeLayout, s, loc)
	if err != nil {
		return time.Time{}, invalid("startsAtLocal must be a date and time such as 2027-03-14T20:00.")
	}
	if t.In(loc).Format(localTimeLayout) != s {
		return time.Time{}, invalid("startsAtLocal does not exist in %s: the clocks skip it.", loc)
	}
	// Clock changes are 30 or 60 minutes, so an earlier instant with the same
	// wall-clock time is at most an hour before.
	for _, back := range []time.Duration{time.Hour, 30 * time.Minute} {
		if earlier := t.Add(-back); earlier.In(loc).Format(localTimeLayout) == s {
			return earlier, nil
		}
	}
	return t, nil
}

// validText is 1 to max characters of valid UTF-8 without control characters,
// which PostgreSQL text and a printed ticket can both hold.
func validText(s string, max int) bool {
	if s == "" || !utf8.ValidString(s) || utf8.RuneCountInString(s) > max {
		return false
	}
	return strings.IndexFunc(s, unicode.IsControl) < 0
}

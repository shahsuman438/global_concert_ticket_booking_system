package booking

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/mail"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"concert-booking/server/internal/common"
	"concert-booking/server/internal/tier"
)

const (
	// MinQuantity and MaxQuantity bound the tickets in one booking, summed
	// over all of its tiers.
	MinQuantity          = 1
	MaxQuantity          = 10
	MaxEmailLength       = 254
	MaxMockUserIDLength  = 64
	MaxIdempotencyKeyLen = 255
	// MaxItems bounds the distinct categories in one booking. Each needs at
	// least one ticket, so MaxQuantity bounds it too.
	MaxItems = MaxQuantity
)

// codePattern is the format of a ticket category code (spec 05 §4). The
// database has the same CHECK.
var codePattern = regexp.MustCompile(`^[A-Z0-9_]{1,32}$`)

// Legacy reports whether the request uses the single-tier form.
func (r Request) Legacy() bool { return r.Items == nil }

// Lines returns the requested tiers in a fixed order, so that neither the hash
// nor the response depends on the order the client sent them in. The three
// original tiers come first, highest reference price first, exactly as before
// categories became data, so stored request hashes still match. Other
// categories follow by code.
func (r Request) Lines() []Item {
	if r.Legacy() {
		return []Item{{Tier: r.Tier, Quantity: r.Quantity}}
	}
	lines := slices.Clone(r.Items)
	slices.SortStableFunc(lines, func(a, b Item) int { return CompareTiers(a.Tier, b.Tier) })
	return lines
}

// CompareTiers orders category codes as Lines does: the three original tiers
// first, highest reference price first, then other codes alphabetically.
func CompareTiers(a, b string) int {
	ta, aKnown := tier.Lookup(a)
	tb, bKnown := tier.Lookup(b)
	switch {
	case aKnown && bKnown:
		return cmp.Compare(tb.PriceCents, ta.PriceCents)
	case aKnown:
		return -1
	case bKnown:
		return 1
	default:
		return cmp.Compare(a, b)
	}
}

// Normalize trims body fields and lowercases the event ID and the email domain.
// The idempotency key is used exactly as sent.
func (r *Request) Normalize() {
	r.EventID = strings.ToLower(strings.TrimSpace(r.EventID))
	r.Tier = strings.TrimSpace(r.Tier)
	for i := range r.Items {
		r.Items[i].Tier = strings.TrimSpace(r.Items[i].Tier)
	}
	r.MockUserID = strings.TrimSpace(r.MockUserID)
	r.Email = strings.TrimSpace(r.Email)
	if at := strings.LastIndex(r.Email, "@"); at >= 0 {
		r.Email = r.Email[:at] + strings.ToLower(r.Email[at:])
	}
}

// Validate checks the request. Call Normalize first.
func (r *Request) Validate() error {
	if r.IdempotencyKey == "" {
		return invalid(CodeMissingIdempotencyKey, "The Idempotency-Key header is required.")
	}
	if len(r.IdempotencyKey) > MaxIdempotencyKeyLen || !isPrintableASCII(r.IdempotencyKey) {
		return invalid(CodeInvalidIdempotencyKey,
			"The Idempotency-Key header must be 1-%d printable ASCII characters.", MaxIdempotencyKeyLen)
	}
	if !common.IsUUID(r.EventID) {
		return InvalidRequest("eventId must be a valid UUID.")
	}
	if err := r.validateLines(); err != nil {
		return err
	}
	if r.MockUserID == "" || utf8.RuneCountInString(r.MockUserID) > MaxMockUserIDLength {
		return InvalidRequest("mockUserId must be 1-%d characters.", MaxMockUserIDLength)
	}
	if r.Email != "" && !validEmail(r.Email) {
		return InvalidRequest("email must be a valid email address of at most %d characters.", MaxEmailLength)
	}
	return nil
}

func (r *Request) validateLines() error {
	if !r.Legacy() {
		if r.Tier != "" || r.Quantity != 0 {
			return InvalidRequest("Send either items or tier and quantity, not both.")
		}
		if len(r.Items) == 0 || len(r.Items) > MaxItems {
			return InvalidRequest("items must list 1-%d tiers.", MaxItems)
		}
	}
	seen := map[string]bool{}
	total := 0
	for _, line := range r.Lines() {
		// Whether the event sells this category is checked against its
		// inventory, inside the booking transaction.
		if !codePattern.MatchString(line.Tier) {
			return InvalidRequest("tier must be a ticket category code of 1-32 capital letters, digits or underscores.")
		}
		if seen[line.Tier] {
			return InvalidRequest("items must not repeat a tier.")
		}
		seen[line.Tier] = true
		// Checking each line also keeps the sum from overflowing.
		if line.Quantity < MinQuantity || line.Quantity > MaxQuantity {
			return InvalidRequest("quantity must be between %d and %d.", MinQuantity, MaxQuantity)
		}
		total += line.Quantity
	}
	if total > MaxQuantity {
		return InvalidRequest("A booking can have at most %d tickets in total.", MaxQuantity)
	}
	return nil
}

// validEmail accepts one plain address with a dotted domain.
func validEmail(s string) bool {
	if len(s) > MaxEmailLength {
		return false
	}
	addr, err := mail.ParseAddress(s)
	if err != nil || addr.Address != s {
		return false
	}
	domain := s[strings.LastIndex(s, "@")+1:]
	return strings.Contains(domain, ".") && !strings.HasPrefix(domain, ".") && !strings.HasSuffix(domain, ".")
}

// Hash fingerprints the booking details so a retry (same hash) can be told
// apart from reuse of a key for a different booking (different hash).
// The user ID and key are not included: they identify the record itself.
//
// A one-tier request without an email hashes exactly as the previous release
// did, so retries in flight during a deployment still replay.
func (r Request) Hash() string {
	lines := r.Lines()
	var tickets string
	if len(lines) == 1 {
		tickets = fmt.Sprintf("%s|%d", lines[0].Tier, lines[0].Quantity)
	} else {
		parts := make([]string, len(lines))
		for i, l := range lines {
			parts[i] = fmt.Sprintf("%s:%d", l.Tier, l.Quantity)
		}
		tickets = strings.Join(parts, ",")
	}
	canonical := fmt.Sprintf("%s|%s|%t", r.EventID, tickets, r.SimulatePaymentFailure)
	if r.Email != "" {
		canonical += "|" + r.Email
	}
	sum := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(sum[:])
}

func isPrintableASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] > 0x7e {
			return false
		}
	}
	return true
}

// Limits of an admin booking search (spec 05 A3).
const (
	DefaultSearchLimit = 20
	MaxSearchLimit     = 100
	MaxSearchQueryLen  = 254
	// MinIDPrefix and MinEmailPart are the shortest queries that search IDs
	// and emails.
	MinIDPrefix  = 4
	MinEmailPart = 3
)

var hexDigits = regexp.MustCompile(`^[0-9a-f]+$`)

// Normalize trims the request and lowercases the event ID.
func (r *SearchRequest) Normalize() {
	r.EventID = strings.ToLower(strings.TrimSpace(r.EventID))
	r.Query = strings.TrimSpace(r.Query)
	r.Status = strings.TrimSpace(r.Status)
	r.Cursor = strings.TrimSpace(r.Cursor)
}

// Filter checks a normalized request, apart from its cursor, and returns the
// filter it asks for. Error messages never repeat the query.
func (r SearchRequest) Filter() (SearchFilter, error) {
	f := SearchFilter{EventID: r.EventID, Status: r.Status, Limit: r.Limit}
	if f.Limit == 0 {
		f.Limit = DefaultSearchLimit
	}
	if f.Limit < 1 || f.Limit > MaxSearchLimit {
		return f, InvalidRequest("limit must be a number from 1 to %d.", MaxSearchLimit)
	}
	if f.EventID != "" && !common.IsUUID(f.EventID) {
		return f, InvalidRequest("eventId must be a valid UUID.")
	}
	if f.Status != "" && f.Status != StatusConfirmed && f.Status != StatusPaymentFailed {
		return f, InvalidRequest("status must be confirmed or payment_failed.")
	}
	match, err := ClassifyQuery(r.Query)
	if err != nil {
		return f, err
	}
	f.Match = match
	return f, nil
}

// ClassifyQuery works out what a search query can match. A whole UUID matches
// that booking ID only. Otherwise 4-32 hex digits (hyphens ignored) match the
// IDs starting with them, and 3 or more characters match part of an email,
// ignoring case. An empty query matches everything and returns nil.
func ClassifyQuery(q string) (*QueryMatch, error) {
	if q == "" {
		return nil, nil
	}
	if !utf8.ValidString(q) || strings.ContainsRune(q, 0) || utf8.RuneCountInString(q) > MaxSearchQueryLen {
		return nil, InvalidRequest("query must be text of at most %d characters.", MaxSearchQueryLen)
	}
	lower := strings.ToLower(q)
	if common.IsUUID(lower) {
		return &QueryMatch{ID: lower}, nil
	}

	m := &QueryMatch{}
	if hex := strings.ReplaceAll(lower, "-", ""); len(hex) >= MinIDPrefix && len(hex) <= 32 && hexDigits.MatchString(hex) {
		m.IDFrom = uuidFromHex(hex + strings.Repeat("0", 32-len(hex)))
		m.IDTo = uuidFromHex(hex + strings.Repeat("f", 32-len(hex)))
	}
	if utf8.RuneCountInString(lower) >= MinEmailPart {
		m.Email = lower
	}
	if m.IDFrom == "" && m.Email == "" {
		return nil, InvalidRequest("Search with at least %d characters of an email or %d of a booking ID.", MinEmailPart, MinIDPrefix)
	}
	return m, nil
}

// uuidFromHex formats 32 hex digits as a hyphenated UUID.
func uuidFromHex(h string) string {
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:32]
}

// TicketCount is the number of admissions in a booking's items.
func TicketCount(items []AdminItem) int {
	n := 0
	for _, it := range items {
		n += it.Quantity
	}
	return n
}

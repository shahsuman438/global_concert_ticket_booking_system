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
	"time"
	"unicode/utf8"
)

const (
	// MinQuantity and MaxQuantity bound the tickets in one booking, summed
	// over all of its tiers.
	MinQuantity          = 1
	MaxQuantity          = 10
	MaxEmailLength       = 254
	MaxMockUserIDLength  = 64
	MaxIdempotencyKeyLen = 255
)

var uuidPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// IsUUID reports whether s is a lowercase, hyphenated UUID.
func IsUUID(s string) bool { return uuidPattern.MatchString(s) }

// Item is the quantity requested from one tier.
type Item struct {
	Tier     string `json:"tier"`
	Quantity int    `json:"quantity"`
}

// Request is a booking request. Any price sent by the client is ignored: the
// struct has no price field, and unknown JSON fields are not an error.
type Request struct {
	EventID string `json:"eventId"`
	Items   []Item `json:"items"`
	// Tier and Quantity are the single-tier form sent by the previous release.
	// Use Lines to read the request whichever form it has.
	Tier       string `json:"tier"`
	Quantity   int    `json:"quantity"`
	MockUserID string `json:"mockUserId"`
	// Email is optional only while clients of the previous release remain.
	// It is personal data: never log it or put it in an error message.
	Email                  string `json:"email"`
	SimulatePaymentFailure bool   `json:"simulatePaymentFailure"`
	// IdempotencyKey comes from the Idempotency-Key header, not the body.
	IdempotencyKey string `json:"-"`
}

// Legacy reports whether the request uses the single-tier form.
func (r Request) Legacy() bool { return r.Items == nil }

// Lines returns the requested tiers, highest price first, so that neither the
// hash nor the response depends on the order the client sent them in.
func (r Request) Lines() []Item {
	if r.Legacy() {
		return []Item{{Tier: r.Tier, Quantity: r.Quantity}}
	}
	lines := slices.Clone(r.Items)
	slices.SortStableFunc(lines, func(a, b Item) int {
		ta, _ := LookupTier(a.Tier)
		tb, _ := LookupTier(b.Tier)
		return cmp.Compare(tb.PriceCents, ta.PriceCents)
	})
	return lines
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
	if !uuidPattern.MatchString(r.EventID) {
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
		if len(r.Items) == 0 || len(r.Items) > len(Tiers) {
			return InvalidRequest("items must list 1-%d tiers.", len(Tiers))
		}
	}
	seen := map[string]bool{}
	total := 0
	for _, line := range r.Lines() {
		if _, ok := LookupTier(line.Tier); !ok {
			return InvalidRequest("tier must be one of VIP, FRONT_ROW or GA.")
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

// BookingItem is one tier of a booking.
type BookingItem struct {
	Tier           string `json:"tier"`
	Quantity       int    `json:"quantity"`
	UnitPriceCents int    `json:"unitPriceCents"`
	LineTotalCents int    `json:"lineTotalCents"`
}

// Booking is a persisted booking as returned by the API.
type Booking struct {
	ID      string        `json:"id"`
	EventID string        `json:"eventId"`
	Items   []BookingItem `json:"items"`
	// Set only for single-tier requests from the previous release.
	Tier            string    `json:"tier,omitempty"`
	Quantity        int       `json:"quantity,omitempty"`
	UnitPriceCents  int       `json:"unitPriceCents,omitempty"`
	TotalPriceCents int       `json:"totalPriceCents"`
	Status          string    `json:"status"`
	CreatedAt       time.Time `json:"createdAt"`
}

const (
	StatusConfirmed     = "confirmed"
	StatusPaymentFailed = "payment_failed"
)

// Result is the outcome of a booking attempt: the HTTP status and the exact
// JSON body to send, and whether it was replayed from an idempotency record.
type Result struct {
	Status   int
	Body     []byte
	Replayed bool
}

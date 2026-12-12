package booking

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/mail"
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
)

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
		ta, _ := tier.Lookup(a.Tier)
		tb, _ := tier.Lookup(b.Tier)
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
		if len(r.Items) == 0 || len(r.Items) > len(tier.All) {
			return InvalidRequest("items must list 1-%d tiers.", len(tier.All))
		}
	}
	seen := map[string]bool{}
	total := 0
	for _, line := range r.Lines() {
		if _, ok := tier.Lookup(line.Tier); !ok {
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

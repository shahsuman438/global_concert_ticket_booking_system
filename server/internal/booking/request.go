package booking

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	MinQuantity          = 1
	MaxQuantity          = 10
	MaxMockUserIDLength  = 64
	MaxIdempotencyKeyLen = 255
)

var uuidPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// Request is a booking request. Any price sent by the client is ignored: the
// struct has no price field, and unknown JSON fields are not an error.
type Request struct {
	EventID                string `json:"eventId"`
	Tier                   string `json:"tier"`
	Quantity               int    `json:"quantity"`
	MockUserID             string `json:"mockUserId"`
	SimulatePaymentFailure bool   `json:"simulatePaymentFailure"`
	// IdempotencyKey comes from the Idempotency-Key header, not the body.
	IdempotencyKey string `json:"-"`
}

// Normalize trims body fields and lowercases the event ID. The idempotency key
// is used exactly as sent.
func (r *Request) Normalize() {
	r.EventID = strings.ToLower(strings.TrimSpace(r.EventID))
	r.Tier = strings.TrimSpace(r.Tier)
	r.MockUserID = strings.TrimSpace(r.MockUserID)
}

// Validate checks the request against the rules in spec §4. Call Normalize first.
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
	if _, ok := LookupTier(r.Tier); !ok {
		return InvalidRequest("tier must be one of VIP, FRONT_ROW or GA.")
	}
	if r.Quantity < MinQuantity || r.Quantity > MaxQuantity {
		return InvalidRequest("quantity must be between %d and %d.", MinQuantity, MaxQuantity)
	}
	if r.MockUserID == "" || utf8.RuneCountInString(r.MockUserID) > MaxMockUserIDLength {
		return InvalidRequest("mockUserId must be 1-%d characters.", MaxMockUserIDLength)
	}
	return nil
}

// Hash fingerprints the booking details so a retry (same hash) can be told
// apart from reuse of a key for a different booking (different hash).
// The user ID and key are not included: they identify the record itself.
func (r Request) Hash() string {
	canonical := fmt.Sprintf("%s|%s|%d|%t", r.EventID, r.Tier, r.Quantity, r.SimulatePaymentFailure)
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

// Booking is a persisted booking as returned by the API.
type Booking struct {
	ID              string    `json:"id"`
	EventID         string    `json:"eventId"`
	Tier            string    `json:"tier"`
	Quantity        int       `json:"quantity"`
	UnitPriceCents  int       `json:"unitPriceCents"`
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

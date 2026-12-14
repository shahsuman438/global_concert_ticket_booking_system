// Package booking takes ticket bookings: validation, the booking transaction,
// idempotent replay and payment simulation.
package booking

import (
	"context"
	"errors"
	"time"

	"concert-booking/server/internal/common"
)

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

// confirmedBody is the response to a confirmed booking.
type confirmedBody struct {
	Booking Booking `json:"booking"`
}

// paymentFailedBody is the response to a declined payment.
type paymentFailedBody struct {
	Error   errorDetail `json:"error"`
	Booking Booking     `json:"booking"`
}

// errorDetail is the "error" object of paymentFailedBody.
type errorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Result is the outcome of a booking attempt: the HTTP status and the exact
// JSON body to send, and whether it was replayed from an idempotency record.
type Result struct {
	Status   int
	Body     []byte
	Replayed bool
}

// Encoder turns a finished booking into the status and body to store and send.
// The service calls it inside the transaction, so it must be fast and local.
type Encoder func(Booking) (status int, body []byte, err error)

// Service is the booking business logic.
type Service interface {
	// Book runs one booking attempt. The request must be normalized and valid.
	Book(ctx context.Context, req Request, encode Encoder) (Result, error)
}

// ErrPaymentDeclined is returned by a PaymentSimulator when the charge fails.
var ErrPaymentDeclined = errors.New("payment declined")

// PaymentSimulator charges an amount. Implementations must be fast and local:
// Charge is called while the inventory row lock is held.
type PaymentSimulator interface {
	Charge(ctx context.Context, amountCents int, simulateFailure bool) error
}

// Repository stores bookings.
type Repository interface {
	// InTx runs fn in one transaction. It commits if fn returns nil and rolls
	// back otherwise. A lock wait that times out returns ErrServiceBusy.
	InTx(ctx context.Context, fn func(Tx) error) error
}

// Tx is what a booking does inside its transaction.
type Tx interface {
	// ClaimKey records the user's idempotency key and reports false if it is
	// already taken. It waits for a concurrent transaction holding the key.
	ClaimKey(ctx context.Context, userID, key, requestHash string) (bool, error)
	// StoredResponse returns what was recorded for a claimed key.
	StoredResponse(ctx context.Context, userID, key string) (StoredResponse, error)
	// LockInventory locks the event's rows for the tiers, in tier order.
	LockInventory(ctx context.Context, eventID string, tiers []string) (Inventory, error)
	DecrementInventory(ctx context.Context, eventID, tier string, quantity int) error
	// InsertBooking writes the booking and its items, and sets ID and CreatedAt.
	InsertBooking(ctx context.Context, b *Booking, userID, email string) error
	// EnqueueConfirmation queues the booking's confirmation email, to be sent
	// after the commit.
	EnqueueConfirmation(ctx context.Context, bookingID string) error
	// SaveResponse records the response for replays and returns the body as
	// stored, which is what must be sent.
	SaveResponse(ctx context.Context, userID, key, bookingID string, status int, body []byte) ([]byte, error)
}

// StoredResponse is an idempotency record. Status is 0 and Body nil if the
// record has no response.
type StoredResponse struct {
	RequestHash string
	Status      int
	Body        []byte
}

// Inventory is the locked stock of an event.
type Inventory struct {
	// Tiers holds the locked tiers; a tier the event lacks is absent.
	Tiers map[string]Stock
	// Started reports whether the event has already begun.
	Started bool
}

// Stock is the name, price and remaining quantity of one tier.
type Stock struct {
	DisplayName string
	PriceCents  int
	Available   int
}

// ─── Administration ──────────────────────────────────────────────────────────

// SearchRequest is the body of an admin booking search. It is a POST body, not
// a query string, so that a searched email never appears in a URL or log.
type SearchRequest struct {
	EventID string `json:"eventId"`
	// Query is a booking ID, the start of one, or part of an email address.
	Query  string `json:"query"`
	Status string `json:"status"`
	Limit  int    `json:"limit"`
	Cursor string `json:"cursor"`
}

// SearchFilter selects a page of bookings, newest first. Zero values mean no
// filter. Personal data: never log it.
type SearchFilter struct {
	EventID string
	Status  string
	// Match holds the forms the query may take. A booking matching any of
	// them is selected. Nil means no query.
	Match *QueryMatch
	After *SearchPosition
	Limit int
	// Search identifies the search for cursors, which belong to one search.
	Search string
}

// QueryMatch is what a search query may be. Empty fields do not apply.
type QueryMatch struct {
	// ID is a whole booking ID.
	ID string
	// IDFrom and IDTo bound the IDs that start with a typed prefix.
	IDFrom, IDTo string
	// Email is a lowercase substring of the email address.
	Email string
}

// SearchPosition is a booking's place in the newest-first order.
type SearchPosition struct {
	CreatedAt time.Time
	ID        string
}

// AdminItem is one category of a booking, with the category's name.
type AdminItem struct {
	Tier           string `json:"tier"`
	DisplayName    string `json:"displayName"`
	Quantity       int    `json:"quantity"`
	UnitPriceCents int    `json:"unitPriceCents"`
	LineTotalCents int    `json:"lineTotalCents"`
}

// AdminBooking is a booking as the admin sees it, with its event. It holds the
// customer's email: only admin routes may send it.
type AdminBooking struct {
	ID        string    `json:"id"`
	EventID   string    `json:"eventId"`
	EventName string    `json:"eventName"`
	Venue     string    `json:"venue"`
	StartsAt  time.Time `json:"startsAt"`
	TimeZone  string    `json:"timeZone"`
	// Email is nil for bookings made before emails were collected.
	Email *string `json:"email"`
	// Items are in the order of Lines, which numbers printed tickets.
	Items           []AdminItem `json:"items"`
	TicketCount     int         `json:"ticketCount"`
	TotalPriceCents int         `json:"totalPriceCents"`
	Status          string      `json:"status"`
	CreatedAt       time.Time   `json:"createdAt"`
}

// SearchPage is one page of bookings.
type SearchPage struct {
	Bookings []AdminBooking
	More     bool
}

// CodeBookingNotFound is returned for an unknown booking.
const CodeBookingNotFound = "BOOKING_NOT_FOUND"

// ErrBookingNotFound is returned for an unknown booking.
var ErrBookingNotFound = &Error{Kind: common.KindNotFound, Code: CodeBookingNotFound,
	Message: "The booking does not exist."}

// AdminRepository reads bookings for the admin.
type AdminRepository interface {
	// SearchBookings returns up to f.Limit+1 bookings matching f, newest first.
	SearchBookings(ctx context.Context, f SearchFilter) ([]AdminBooking, error)
	// AdminBooking returns one booking, or ErrBookingNotFound.
	AdminBooking(ctx context.Context, id string) (AdminBooking, error)
}

// AdminService is the business logic of the admin booking pages.
type AdminService interface {
	Search(ctx context.Context, f SearchFilter) (SearchPage, error)
	Get(ctx context.Context, id string) (AdminBooking, error)
}

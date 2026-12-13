// Package notification emails users about their bookings.
package notification

import (
	"context"
	"errors"
	"time"
)

// Message is one email. To is personal data: never log it or put it in an error.
type Message struct {
	// DedupeKey is the same every time one email is retried, so that a provider
	// can drop repeats.
	DedupeKey string
	To        string
	Subject   string
	Body      string
}

// Sender delivers email. Its errors must not contain the address. An error
// marked with tasks.Permanent is not retried.
type Sender interface {
	Send(ctx context.Context, m Message) error
}

// Ticket is what a confirmation email says about a booking.
type Ticket struct {
	BookingID       string
	Email           string // empty if the booking has none
	EventName       string
	Venue           string
	StartsAt        time.Time
	Lines           []Line
	TotalPriceCents int
}

// Line is one tier of a ticket.
type Line struct {
	Tier           string
	Quantity       int
	UnitPriceCents int
}

// ErrBookingNotFound is returned by Tickets for an unknown booking.
var ErrBookingNotFound = errors.New("booking not found")

// Tickets looks bookings up.
type Tickets interface {
	Ticket(ctx context.Context, bookingID string) (Ticket, error)
}

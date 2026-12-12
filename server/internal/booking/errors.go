package booking

import (
	"fmt"
	"net/http"
	"strings"
)

// Error is a domain error with a stable machine-readable code and the HTTP
// status it maps to (spec §4).
type Error struct {
	Status  int
	Code    string
	Message string
	// Details lists the short tiers of an INSUFFICIENT_INVENTORY error.
	Details []Shortage
}

// Shortage is a tier with fewer tickets left than were requested.
type Shortage struct {
	Tier      string `json:"tier"`
	Available int    `json:"available"`
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

// Is lets errors.Is match domain errors by code, regardless of message.
func (e *Error) Is(target error) bool {
	t, ok := target.(*Error)
	return ok && t.Code == e.Code
}

const (
	CodeInvalidRequest        = "INVALID_REQUEST"
	CodeMissingIdempotencyKey = "MISSING_IDEMPOTENCY_KEY"
	CodeInvalidIdempotencyKey = "INVALID_IDEMPOTENCY_KEY"
	CodePaymentFailed         = "PAYMENT_FAILED"
	CodeEventNotFound         = "EVENT_NOT_FOUND"
	CodeInsufficientInventory = "INSUFFICIENT_INVENTORY"
	CodeIdempotencyKeyReused  = "IDEMPOTENCY_KEY_REUSED"
	CodeEventClosed           = "EVENT_CLOSED"
	CodeServiceBusy           = "SERVICE_BUSY"
	CodeInternal              = "INTERNAL_ERROR"
)

var (
	ErrEventNotFound = &Error{Status: http.StatusNotFound, Code: CodeEventNotFound,
		Message: "The event does not exist or has no tickets for this tier."}
	ErrInsufficientInventory = &Error{Status: http.StatusConflict, Code: CodeInsufficientInventory,
		Message: "Not enough tickets are available."}
	ErrIdempotencyKeyReused = &Error{Status: http.StatusUnprocessableEntity, Code: CodeIdempotencyKeyReused,
		Message: "This Idempotency-Key was already used for a different booking request."}
	ErrEventClosed = &Error{Status: http.StatusConflict, Code: CodeEventClosed,
		Message: "Booking is closed: this event has already started."}
	ErrServiceBusy = &Error{Status: http.StatusServiceUnavailable, Code: CodeServiceBusy,
		Message: "Booking is very busy right now. No tickets were booked; please try again."}
)

func invalid(code, format string, args ...any) *Error {
	return &Error{Status: http.StatusBadRequest, Code: code, Message: fmt.Sprintf(format, args...)}
}

// InvalidRequest is a 400 error for a malformed or invalid request body.
func InvalidRequest(format string, args ...any) *Error {
	return invalid(CodeInvalidRequest, format, args...)
}

// InsufficientInventory reports how many tickets remain for each short tier.
func InsufficientInventory(short ...Shortage) *Error {
	msgs := make([]string, len(short))
	for i, s := range short {
		name := DisplayName(s.Tier)
		switch s.Available {
		case 0:
			msgs[i] = fmt.Sprintf("%s tickets are sold out.", name)
		case 1:
			msgs[i] = fmt.Sprintf("Only 1 %s ticket remains.", name)
		default:
			msgs[i] = fmt.Sprintf("Only %d %s tickets remain.", s.Available, name)
		}
	}
	return &Error{Status: http.StatusConflict, Code: CodeInsufficientInventory,
		Message: strings.Join(msgs, " "), Details: short}
}

package booking

import (
	"fmt"
	"strings"

	"concert-booking/server/internal/common"
	"concert-booking/server/internal/tier"
)

// Error is a domain error with a stable machine-readable code.
type Error = common.Error

// Shortage is a tier with fewer tickets left than were requested.
type Shortage struct {
	Tier      string `json:"tier"`
	Available int    `json:"available"`
	// DisplayName names the tier in the message. It is not sent in details.
	DisplayName string `json:"-"`
}

const (
	CodeInvalidRequest        = common.CodeInvalidRequest
	CodeMissingIdempotencyKey = "MISSING_IDEMPOTENCY_KEY"
	CodeInvalidIdempotencyKey = "INVALID_IDEMPOTENCY_KEY"
	CodePaymentFailed         = "PAYMENT_FAILED"
	CodeEventNotFound         = common.CodeEventNotFound
	CodeInsufficientInventory = "INSUFFICIENT_INVENTORY"
	CodeIdempotencyKeyReused  = "IDEMPOTENCY_KEY_REUSED"
	CodeEventClosed           = "EVENT_CLOSED"
	CodeServiceBusy           = "SERVICE_BUSY"
	CodeInternal              = common.CodeInternal
)

var (
	ErrEventNotFound = &Error{Kind: common.KindNotFound, Code: CodeEventNotFound,
		Message: "The event does not exist or has no tickets for this tier."}
	ErrInsufficientInventory = &Error{Kind: common.KindConflict, Code: CodeInsufficientInventory,
		Message: "Not enough tickets are available."}
	ErrIdempotencyKeyReused = &Error{Kind: common.KindUnprocessable, Code: CodeIdempotencyKeyReused,
		Message: "This Idempotency-Key was already used for a different booking request."}
	ErrEventClosed = &Error{Kind: common.KindConflict, Code: CodeEventClosed,
		Message: "Booking is closed: this event has already started."}
	ErrServiceBusy = &Error{Kind: common.KindBusy, Code: CodeServiceBusy,
		Message: "Booking is very busy right now. No tickets were booked; please try again."}
)

func invalid(code, format string, args ...any) *Error {
	return &Error{Kind: common.KindInvalid, Code: code, Message: fmt.Sprintf(format, args...)}
}

// InvalidRequest is a 400 error for a malformed or invalid request body.
func InvalidRequest(format string, args ...any) *Error {
	return invalid(CodeInvalidRequest, format, args...)
}

// InsufficientInventory reports how many tickets remain for each short tier.
func InsufficientInventory(short ...Shortage) *Error {
	msgs := make([]string, len(short))
	for i, s := range short {
		name := s.DisplayName
		if name == "" {
			name = tier.DisplayName(s.Tier)
		}
		switch s.Available {
		case 0:
			msgs[i] = fmt.Sprintf("%s tickets are sold out.", name)
		case 1:
			msgs[i] = fmt.Sprintf("Only 1 %s ticket remains.", name)
		default:
			msgs[i] = fmt.Sprintf("Only %d %s tickets remain.", s.Available, name)
		}
	}
	return &Error{Kind: common.KindConflict, Code: CodeInsufficientInventory,
		Message: strings.Join(msgs, " "), Details: short}
}

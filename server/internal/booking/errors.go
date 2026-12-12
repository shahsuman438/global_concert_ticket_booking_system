package booking

import (
	"fmt"
	"net/http"
)

// Error is a domain error with a stable machine-readable code and the HTTP
// status it maps to (spec §4).
type Error struct {
	Status  int
	Code    string
	Message string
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
	CodeInternal              = "INTERNAL_ERROR"
)

var (
	ErrEventNotFound = &Error{http.StatusNotFound, CodeEventNotFound,
		"The event does not exist or has no tickets for this tier."}
	ErrInsufficientInventory = &Error{http.StatusConflict, CodeInsufficientInventory,
		"Not enough tickets are available."}
	ErrIdempotencyKeyReused = &Error{http.StatusUnprocessableEntity, CodeIdempotencyKeyReused,
		"This Idempotency-Key was already used for a different booking request."}
)

func invalid(code, format string, args ...any) *Error {
	return &Error{Status: http.StatusBadRequest, Code: code, Message: fmt.Sprintf(format, args...)}
}

// InvalidRequest is a 400 error for a malformed or invalid request body.
func InvalidRequest(format string, args ...any) *Error {
	return invalid(CodeInvalidRequest, format, args...)
}

// InsufficientInventory reports how many tickets remain for the tier.
func InsufficientInventory(tier string, available int) *Error {
	name := DisplayName(tier)
	var msg string
	switch available {
	case 0:
		msg = fmt.Sprintf("%s tickets are sold out.", name)
	case 1:
		msg = fmt.Sprintf("Only 1 %s ticket remains.", name)
	default:
		msg = fmt.Sprintf("Only %d %s tickets remain.", available, name)
	}
	return &Error{Status: http.StatusConflict, Code: CodeInsufficientInventory, Message: msg}
}

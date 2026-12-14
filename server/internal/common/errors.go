// Package common holds what the domain modules share: the domain error type,
// HTTP response writers and the generic request handlers.
package common

import "regexp"

// Kind classifies a domain error without reference to any transport.
type Kind int

const (
	KindInvalid       Kind = iota + 1 // the input is malformed or not allowed
	KindNotFound                      // the thing asked for does not exist
	KindConflict                      // the current state does not allow it
	KindUnprocessable                 // the input contradicts an earlier request
	KindBusy                          // try again shortly
)

// Error is a domain error with a stable machine-readable code.
type Error struct {
	Kind    Kind
	Code    string
	Message string
	// Details is optional structured data sent to the client.
	Details any
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

// Is lets errors.Is match domain errors by code, regardless of message.
func (e *Error) Is(target error) bool {
	t, ok := target.(*Error)
	return ok && t.Code == e.Code
}

// Error codes used by more than one domain.
const (
	CodeInvalidRequest = "INVALID_REQUEST"
	CodeEventNotFound  = "EVENT_NOT_FOUND"
	CodeInternal       = "INTERNAL_ERROR"
	CodeNotFound       = "NOT_FOUND"
	CodeUnauthorized   = "UNAUTHORIZED"
)

var uuidPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// IsUUID reports whether s is a lowercase, hyphenated UUID.
func IsUUID(s string) bool { return uuidPattern.MatchString(s) }

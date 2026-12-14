package common

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"time"
)

// Endpoint describes one route: how to read its input, which service method to
// call and how to write the result.
type Endpoint[In, Out any] struct {
	// Decode reads and validates the request.
	Decode func(http.ResponseWriter, *http.Request) (In, error)
	// Call invokes the service.
	Call func(context.Context, In) (Out, error)
	// Respond writes a successful result.
	Respond func(http.ResponseWriter, Out)
	// Timeout bounds Call. Zero means no limit beyond the request's own.
	Timeout time.Duration
	// Logger, LogMessage and FailureMessage report an error that is not a
	// domain error: it is logged, and the client gets a 500.
	Logger         *slog.Logger
	LogMessage     string
	FailureMessage string
}

// Create handles a request that creates something.
func Create[In, Out any](e Endpoint[In, Out]) http.HandlerFunc { return e.handle() }

// Get handles a request that lists things.
func Get[In, Out any](e Endpoint[In, Out]) http.HandlerFunc { return e.handle() }

// GetBy handles a request for one thing, chosen by ID or another criterion.
func GetBy[In, Out any](e Endpoint[In, Out]) http.HandlerFunc { return e.handle() }

// handle runs the request and writes either the result or the error.
func (e Endpoint[In, Out]) handle() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		out, err := e.run(w, r)
		if err != nil {
			e.fail(w, err)
			return
		}
		e.Respond(w, out)
	}
}

// run reads the input and passes it to the service.
func (e Endpoint[In, Out]) run(w http.ResponseWriter, r *http.Request) (Out, error) {
	in, err := e.Decode(w, r)
	if err != nil {
		var none Out
		return none, err
	}

	ctx := r.Context()
	if e.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, e.Timeout)
		defer cancel()
	}
	return e.Call(ctx, in)
}

// fail reports a domain error to the client as it is. Any other error is logged
// and hidden behind a 500.
func (e Endpoint[In, Out]) fail(w http.ResponseWriter, err error) {
	var domainErr *Error
	if errors.As(err, &domainErr) {
		WriteDomainError(w, domainErr)
		return
	}
	e.Logger.Error(e.LogMessage, "error", err)
	WriteError(w, http.StatusInternalServerError, CodeInternal, e.FailureMessage)
}

// DecodeJSON reads exactly one JSON value of at most maxBytes from the body
// into dst. It reports false for an empty, malformed or oversized body, or one
// with trailing data.
func DecodeJSON(w http.ResponseWriter, r *http.Request, maxBytes int64, dst any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBytes))
	return dec.Decode(dst) == nil && errors.Is(dec.Decode(&struct{}{}), io.EOF)
}

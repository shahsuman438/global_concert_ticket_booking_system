package common

import (
	"context"
	"errors"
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

func (e Endpoint[In, Out]) handle() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		in, err := e.Decode(w, r)
		if err != nil {
			e.fail(w, err)
			return
		}
		ctx := r.Context()
		if e.Timeout > 0 {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, e.Timeout)
			defer cancel()
		}
		out, err := e.Call(ctx, in)
		if err != nil {
			e.fail(w, err)
			return
		}
		e.Respond(w, out)
	}
}

func (e Endpoint[In, Out]) fail(w http.ResponseWriter, err error) {
	var de *Error
	if errors.As(err, &de) {
		WriteDomainError(w, de)
		return
	}
	e.Logger.Error(e.LogMessage, "error", err)
	WriteError(w, http.StatusInternalServerError, CodeInternal, e.FailureMessage)
}

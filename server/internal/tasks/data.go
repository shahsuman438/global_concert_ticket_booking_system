// Package tasks runs work from a queue held in PostgreSQL. It knows nothing
// about what the tasks do, and imports no other internal package.
package tasks

import (
	"context"
	"encoding/json"
	"errors"
	"time"
)

// BookingConfirmationEmail names the task that emails a ticket. Its data is a
// BookingData.
const BookingConfirmationEmail = "booking_confirmation_email"

// The values of task_queue.status.
const (
	StatusQueued     = "queued"
	StatusProcessing = "processing"
	StatusSucceeded  = "succeeded"
	StatusFailed     = "failed"
)

// The worker's defaults, used where Options has a zero field.
const (
	defaultPollInterval = time.Second
	defaultTimeout      = 10 * time.Second // of one handler run
	defaultLease        = time.Minute      // must exceed defaultTimeout
	defaultBackoffBase  = 133 * time.Second
	defaultBackoffCap   = 15 * time.Minute
)

const (
	// dbTimeout bounds each queue query.
	dbTimeout = 5 * time.Second
	// maxErrorWait bounds the pause between polls while the database fails.
	maxErrorWait = 30 * time.Second
	// abortGrace is how long Stop waits for a task it has cancelled.
	abortGrace = 2 * time.Second
	// leaseExpiredError is stored when a worker died on a task's last attempt.
	leaseExpiredError = "lease expired on the last attempt"
)

// BookingData is the input of a task about one booking.
type BookingData struct {
	BookingID string `json:"bookingId"`
}

// Task is one claimed row of the queue.
type Task struct {
	ID   string
	Name string
	// Attempts counts this attempt, starting at 1.
	Attempts    int
	MaxAttempts int
}

// Handler runs one task. data is metadata.data. A handler may be run more than
// once for the same task, and must return when ctx is done. Its errors are
// stored and logged, so they must hold no personal data.
type Handler func(ctx context.Context, task Task, data json.RawMessage) error

// Claim is a task taken from the queue, with its input.
type Claim struct {
	Task Task
	Data json.RawMessage
}

// Repository is the queue's storage. The methods that record a result change
// nothing if the task has since been claimed again.
type Repository interface {
	// Claim takes the oldest due task with one of the names and leases it. It
	// reports false if there is none.
	Claim(ctx context.Context, names []string, lease time.Duration) (Claim, bool, error)
	Succeed(ctx context.Context, task Task) error
	// Retry queues the task to run again after delay.
	Retry(ctx context.Context, task Task, delay time.Duration, lastError string) error
	Fail(ctx context.Context, task Task, lastError string) error
	// Release queues the task again without using up the attempt.
	Release(ctx context.Context, task Task) error
}

type permanentError struct{ err error }

func (e permanentError) Error() string { return e.err.Error() }
func (e permanentError) Unwrap() error { return e.err }

// Permanent marks an error that retrying cannot fix.
func Permanent(err error) error {
	if err == nil {
		return nil
	}
	return permanentError{err}
}

// IsPermanent reports whether err was marked with Permanent.
func IsPermanent(err error) bool {
	var p permanentError
	return errors.As(err, &p)
}

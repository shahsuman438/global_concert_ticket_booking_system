package booking_test

import (
	"context"
	"errors"
	"testing"

	. "concert-booking/server/internal/booking"
)

// emailTasks returns how many confirmation emails are queued for the event, and
// how many of those hold the address.
func (f fixture) emailTasks(t *testing.T, email string) (queued, leaked int) {
	t.Helper()
	if err := f.Pool.QueryRow(context.Background(), `
		SELECT count(*), count(*) FILTER (WHERE strpos(q.metadata::text, $2) > 0)
		FROM task_queue q
		JOIN bookings b ON b.id::text = q.metadata->'data'->>'bookingId'
		WHERE b.event_id = $1 AND q.metadata->>'task' = 'booking_confirmation_email'`,
		f.eventID, email).Scan(&queued, &leaked); err != nil {
		t.Fatalf("count tasks: %v", err)
	}
	return queued, leaked
}

func TestBookingQueuesOneEmailTask(t *testing.T) {
	const email = "fan@example.com"
	f := newFixture(t, map[string]int{"VIP": 10})
	req := f.request("VIP", 1, "confirmed")
	req.Email = email

	for range 2 { // the second is a replay
		if _, err := f.book(t, req); err != nil {
			t.Fatal(err)
		}
	}
	if queued, leaked := f.emailTasks(t, email); queued != 1 || leaked != 0 {
		t.Fatalf("queued %d, holding the address %d", queued, leaked)
	}

	declined := f.request("VIP", 1, "declined")
	declined.Email, declined.SimulatePaymentFailure = email, true
	if _, err := f.book(t, declined); err != nil {
		t.Fatal(err)
	}
	if _, err := f.book(t, f.request("VIP", 1, "no-email")); err != nil {
		t.Fatal(err)
	}

	// Fails after the task is written, so the task must roll back with the rest.
	failed := f.request("VIP", 1, "rolled-back")
	failed.Email = email
	boom := errors.New("boom")
	if _, err := f.service.Book(context.Background(), failed,
		func(Booking) (int, []byte, error) { return 0, nil, boom }); !errors.Is(err, boom) {
		t.Fatalf("got %v", err)
	}

	if queued, _ := f.emailTasks(t, email); queued != 1 {
		t.Fatalf("queued %d, want 1", queued)
	}
}

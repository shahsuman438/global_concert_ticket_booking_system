package notification

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"concert-booking/server/internal/tasks"
	"concert-booking/server/internal/tier"
)

// ConfirmationHandler handles tasks.BookingConfirmationEmail.
func ConfirmationHandler(tickets Tickets, sender Sender) tasks.Handler {
	return func(ctx context.Context, task tasks.Task, data json.RawMessage) error {
		var in tasks.BookingData
		if err := json.Unmarshal(data, &in); err != nil {
			return tasks.Permanent(fmt.Errorf("decode task data: %w", err))
		}
		t, err := tickets.Ticket(ctx, in.BookingID)
		if errors.Is(err, ErrBookingNotFound) {
			return tasks.Permanent(err)
		}
		if err != nil {
			return fmt.Errorf("load ticket: %w", err)
		}
		if t.Email == "" {
			return tasks.Permanent(errors.New("booking has no email address"))
		}
		if err := sender.Send(ctx, Message{
			DedupeKey: task.ID,
			To:        t.Email,
			Subject:   "Your tickets for " + t.EventName,
			Body:      body(t),
		}); err != nil {
			return fmt.Errorf("send confirmation: %w", err)
		}
		return nil
	}
}

// body renders the ticket as plain text.
func body(t Ticket) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Booking reference: %s\n\n%s\n%s\n%s\n\n",
		t.BookingID, t.EventName, t.Venue, t.StartsAt.UTC().Format(time.RFC1123))
	for _, l := range t.Lines {
		fmt.Fprintf(&b, "%d x %s at %s = %s\n",
			l.Quantity, tier.DisplayName(l.Tier), dollars(l.UnitPriceCents), dollars(l.Quantity*l.UnitPriceCents))
	}
	fmt.Fprintf(&b, "\nTotal paid: %s\n", dollars(t.TotalPriceCents))
	return b.String()
}

func dollars(cents int) string {
	return fmt.Sprintf("$%d.%02d", cents/100, cents%100)
}

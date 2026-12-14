package notification_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	. "concert-booking/server/internal/notification"
	"concert-booking/server/internal/tasks"
)

const address = "fan@example.com"

type fakeTickets struct {
	ticket Ticket
	err    error
}

func (f fakeTickets) Ticket(context.Context, string) (Ticket, error) { return f.ticket, f.err }

type fakeSender struct {
	sent []Message
	err  error
}

func (f *fakeSender) Send(_ context.Context, m Message) error {
	f.sent = append(f.sent, m)
	return f.err
}

func ticket() Ticket {
	return Ticket{
		BookingID: "b-1", Email: address, EventName: "Global Concert", Venue: "Arena",
		StartsAt:        time.Date(2027, 3, 4, 19, 30, 0, 0, time.UTC),
		Lines:           []Line{{DisplayName: "VIP", Quantity: 2, UnitPriceCents: 10000}, {DisplayName: "General Admission", Quantity: 1, UnitPriceCents: 1005}},
		TotalPriceCents: 21005,
	}
}

func handle(tickets Tickets, sender Sender, data string) error {
	task := tasks.Task{ID: "task-1"}
	return ConfirmationHandler(tickets, sender)(context.Background(), task, json.RawMessage(data))
}

func TestConfirmationSendsTheTicket(t *testing.T) {
	sender := &fakeSender{}
	if err := handle(fakeTickets{ticket: ticket()}, sender, `{"bookingId":"b-1"}`); err != nil {
		t.Fatal(err)
	}
	if len(sender.sent) != 1 {
		t.Fatalf("sent %d messages", len(sender.sent))
	}
	m := sender.sent[0]
	if m.To != address || m.DedupeKey != "task-1" || m.Subject != "Your tickets for Global Concert" {
		t.Errorf("got to=%q key=%q subject=%q", m.To, m.DedupeKey, m.Subject)
	}
	for _, want := range []string{
		"Booking reference: b-1", "Arena", "Thu, 04 Mar 2027 19:30:00 UTC",
		"2 x VIP at $100.00 = $200.00", "1 x General Admission at $10.05 = $10.05", "Total paid: $210.05",
	} {
		if !strings.Contains(m.Body, want) {
			t.Errorf("body lacks %q:\n%s", want, m.Body)
		}
	}
}

func TestConfirmationErrors(t *testing.T) {
	noEmail := ticket()
	noEmail.Email = ""
	cases := []struct {
		name      string
		tickets   fakeTickets
		sendErr   error
		data      string
		permanent bool
	}{
		{"bad data", fakeTickets{}, nil, `[]`, true},
		{"no booking", fakeTickets{err: ErrBookingNotFound}, nil, `{}`, true},
		{"no email", fakeTickets{ticket: noEmail}, nil, `{}`, true},
		{"database down", fakeTickets{err: errors.New("down")}, nil, `{}`, false},
		{"provider down", fakeTickets{ticket: ticket()}, errors.New("down"), `{}`, false},
		{"address rejected", fakeTickets{ticket: ticket()}, tasks.Permanent(errors.New("rejected")), `{}`, true},
	}
	for _, tc := range cases {
		err := handle(tc.tickets, &fakeSender{err: tc.sendErr}, tc.data)
		if err == nil || tasks.IsPermanent(err) != tc.permanent || strings.Contains(err.Error(), address) {
			t.Errorf("%s: got %v, permanent=%v", tc.name, err, tasks.IsPermanent(err))
		}
	}
}

func TestSimulatorNeverLogsTheAddress(t *testing.T) {
	var log bytes.Buffer
	sim := Simulator{Logger: slog.New(slog.NewJSONHandler(&log, nil))}
	m := Message{DedupeKey: "k", To: address, Subject: "subject", Body: "the ticket"}

	if err := sim.Send(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(log.String(), "the ticket") || strings.Contains(log.String(), address) {
		t.Fatalf("log: %s", log.String())
	}

	sim.FailureRate = 1
	if err := sim.Send(context.Background(), m); err == nil || strings.Contains(err.Error(), address) {
		t.Fatalf("got %v", err)
	}
}

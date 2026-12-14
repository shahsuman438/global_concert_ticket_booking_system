package notification_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"concert-booking/server/internal/booking"
	"concert-booking/server/tests/testdb"

	. "concert-booking/server/internal/notification"
)

func TestMain(m *testing.M) { testdb.Main(m, "notification") }

func TestRepositoryLoadsTheTicket(t *testing.T) {
	f := testdb.NewFixture(t, map[string]int{"VIP": 5, "GA": 5})
	req := booking.Request{
		EventID: f.EventID, MockUserID: f.UserID, IdempotencyKey: "k", Email: address,
		Items: []booking.Item{{Tier: "GA", Quantity: 1}, {Tier: "VIP", Quantity: 2}},
	}
	req.Normalize()
	var id string
	service := booking.NewService(booking.NewRepository(f.Pool), booking.LocalSimulator{})
	if _, err := service.Book(context.Background(), req, func(b booking.Booking) (int, []byte, error) {
		id = b.ID
		return booking.EncodeResponse(b)
	}); err != nil {
		t.Fatal(err)
	}

	repo := NewRepository(f.Pool)
	got, err := repo.Ticket(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	want := []Line{{DisplayName: "VIP", Quantity: 2, UnitPriceCents: 10000}, {DisplayName: "General Admission", Quantity: 1, UnitPriceCents: 1000}}
	if got.Email != address || got.EventName != "Test Event" || got.TotalPriceCents != 21000 || !slices.Equal(got.Lines, want) {
		t.Fatalf("got %+v", got)
	}

	for _, unknown := range []string{"00000000-0000-0000-0000-000000000000", "not-a-uuid"} {
		if _, err := repo.Ticket(context.Background(), unknown); !errors.Is(err, ErrBookingNotFound) {
			t.Errorf("%s: got %v", unknown, err)
		}
	}
}

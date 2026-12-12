package booking_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"concert-booking/server/tests/testdb"

	. "concert-booking/server/internal/booking"
)

var testPool *pgxpool.Pool

func TestMain(m *testing.M) { testdb.Main(m, "booking") }

// fixture is an isolated event with its own inventory and mock user.
type fixture struct {
	testdb.Fixture
	service Service
	eventID string
	userID  string
}

// newFixture creates an event with the given quantity per tier code.
func newFixture(t *testing.T, inventory map[string]int) fixture {
	t.Helper()
	f := testdb.NewFixture(t, inventory)
	testPool = f.Pool
	service := NewService(NewRepository(f.Pool), LocalSimulator{})
	return fixture{Fixture: f, service: service, eventID: f.EventID, userID: f.UserID}
}

func (f fixture) request(tier string, qty int, key string) Request {
	req := Request{
		EventID:        f.eventID,
		Tier:           tier,
		Quantity:       qty,
		MockUserID:     f.userID,
		IdempotencyKey: key,
	}
	req.Normalize()
	return req
}

func (f fixture) book(t *testing.T, req Request) (Result, error) {
	t.Helper()
	return f.service.Book(context.Background(), req, EncodeResponse)
}

func (f fixture) available(t *testing.T, tierCode string) int {
	t.Helper()
	return f.Available(t, tierCode)
}

func (f fixture) bookings(t *testing.T, status string) (rows, quantity int) {
	t.Helper()
	return f.Bookings(t, status)
}

func (f fixture) idempotencyRecords(t *testing.T) int {
	t.Helper()
	return f.IdempotencyRecords(t)
}

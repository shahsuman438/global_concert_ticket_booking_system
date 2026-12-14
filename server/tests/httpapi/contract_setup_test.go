package httpapi_test

// The only contract test file that knows how the application is wired.

import (
	"io"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"concert-booking/server/internal/booking"
	"concert-booking/server/internal/event"
	"concert-booking/server/internal/httpapi"
	"concert-booking/server/tests/testdb"
)

func TestMain(m *testing.M) { testdb.Main(m, "contract") }

// adminKey is the admin login key in these tests.
const adminKey = "contract-test-admin-key"

func newApp(pool *pgxpool.Pool) http.Handler {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	events := event.NewService(event.NewRepository(pool))
	bookings := booking.NewService(booking.NewRepository(pool), booking.LocalSimulator{})
	return httpapi.NewRouter(httpapi.Deps{
		Logger: logger,
		DB:     pool,
		Controllers: []httpapi.Controller{
			event.NewController(events, logger),
			booking.NewController(bookings, logger),
		},
		AdminControllers: []httpapi.Controller{
			event.NewAdminController(event.NewAdminService(event.NewAdminRepository(pool), time.Now), logger),
			booking.NewAdminController(booking.NewAdminService(booking.NewAdminRepository(pool)), logger),
		},
		AdminLoginKey: adminKey,
		CORSOrigins:   []string{"http://app.example"},
	})
}

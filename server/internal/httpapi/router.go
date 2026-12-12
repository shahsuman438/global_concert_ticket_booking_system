// Package httpapi wires HTTP routes, middleware, and handlers.
package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"concert-booking/server/internal/booking"
	"concert-booking/server/internal/store"
)

// Pinger reports whether the database is reachable.
type Pinger interface {
	Ping(ctx context.Context) error
}

// EventLister reads the event catalog.
type EventLister interface {
	// ListEvents returns a page of future events and whether more follow.
	ListEvents(ctx context.Context, f store.EventFilter) ([]store.EventSummary, bool, error)
	GetEvent(ctx context.Context, id string) (store.Event, error)
}

// Booker runs a booking attempt. The request is normalized and validated.
type Booker interface {
	Book(ctx context.Context, req booking.Request, pay booking.PaymentSimulator) (booking.Result, error)
}

// Deps are the router's dependencies.
type Deps struct {
	Logger      *slog.Logger
	DB          Pinger
	Events      EventLister
	Bookings    Booker
	Payments    booking.PaymentSimulator
	CORSOrigins []string
}

type handlers struct {
	Deps
}

func NewRouter(d Deps) http.Handler {
	h := &handlers{Deps: d}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", h.health)
	mux.HandleFunc("GET /api/events", h.listEvents)
	mux.HandleFunc("GET /api/events/{id}", h.getEvent)
	mux.HandleFunc("POST /api/bookings", h.createBooking)

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "route not found")
	})

	return recoverer(d.Logger, requestLogger(d.Logger, cors(d.CORSOrigins, mux)))
}

func (h *handlers) health(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := h.DB.Ping(ctx); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "unavailable"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

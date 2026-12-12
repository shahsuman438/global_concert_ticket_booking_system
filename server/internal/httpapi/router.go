// Package httpapi wires HTTP routes, middleware, and handlers.
package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"concert-booking/server/internal/common"
)

// Pinger reports whether the database is reachable.
type Pinger interface {
	Ping(ctx context.Context) error
}

// Controller adds a domain's routes.
type Controller interface {
	Register(mux *http.ServeMux)
}

// Deps are the router's dependencies.
type Deps struct {
	Logger      *slog.Logger
	DB          Pinger
	Controllers []Controller
	CORSOrigins []string
}

type handlers struct {
	Deps
}

// NewRouter builds the API from the health check and the domain controllers.
func NewRouter(d Deps) http.Handler {
	h := &handlers{Deps: d}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", h.health)
	for _, c := range d.Controllers {
		c.Register(mux)
	}

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		common.WriteError(w, http.StatusNotFound, "NOT_FOUND", "route not found")
	})

	return recoverer(d.Logger, requestLogger(d.Logger, cors(d.CORSOrigins, mux)))
}

func (h *handlers) health(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := h.DB.Ping(ctx); err != nil {
		common.WriteJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "unavailable"})
		return
	}
	common.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

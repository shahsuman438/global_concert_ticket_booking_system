// Package httpapi wires HTTP routes, middleware, and handlers.
package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	httpSwagger "github.com/swaggo/http-swagger/v2"

	_ "concert-booking/server/docs" // registers the generated API description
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
	// AdminControllers add routes under /api/admin/, which require AdminLoginKey.
	AdminControllers []Controller
	// AdminLoginKey enables the admin API if it has at least MinAdminLoginKeyLength
	// characters.
	AdminLoginKey string
	CORSOrigins   []string
}

type healthBody struct {
	Status string `json:"status"`
}

type handlers struct {
	Deps
}

// NewRouter builds the API from the health check and the domain controllers.
func NewRouter(d Deps) http.Handler {
	h := &handlers{Deps: d}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", h.health)
	mux.Handle("GET /swagger/", httpSwagger.WrapHandler)
	for _, c := range d.Controllers {
		c.Register(mux)
	}
	mux.Handle("/api/admin/", requireAdmin(d.AdminLoginKey, adminMux(d.AdminControllers)))
	logAdminStatus(d.Logger, d.AdminLoginKey)

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		common.WriteError(w, http.StatusNotFound, "NOT_FOUND", "route not found")
	})

	return recoverer(d.Logger, requestLogger(d.Logger, cors(d.CORSOrigins, mux)))
}

// logAdminStatus says at startup why the admin API is off, so that a key that
// is too short does not fail silently. It never logs the key itself.
func logAdminStatus(logger *slog.Logger, key string) {
	switch n := len(key); {
	case n == 0:
		logger.Info("admin API disabled: ADMIN_LOGIN_KEY is not set")
	case n < MinAdminLoginKeyLength:
		logger.Warn("admin API disabled: ADMIN_LOGIN_KEY is too short",
			"length", n, "minimum", MinAdminLoginKeyLength)
	}
}

// adminMux holds the admin routes, which are reached only after the key
// check.
func adminMux(controllers []Controller) http.Handler {
	mux := http.NewServeMux()
	for _, c := range controllers {
		c.Register(mux)
	}
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		common.WriteError(w, http.StatusNotFound, common.CodeNotFound, "route not found")
	})
	return mux
}

// health godoc
//
//	@Summary	Health check, including the database
//	@Tags		health
//	@Produce	json
//	@Success	200	{object}	healthBody	"status: ok"
//	@Failure	503	{object}	healthBody	"status: unavailable"
//	@Router		/healthz [get]
func (h *handlers) health(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := h.DB.Ping(ctx); err != nil {
		common.WriteJSON(w, http.StatusServiceUnavailable, healthBody{Status: "unavailable"})
		return
	}
	common.WriteJSON(w, http.StatusOK, healthBody{Status: "ok"})
}

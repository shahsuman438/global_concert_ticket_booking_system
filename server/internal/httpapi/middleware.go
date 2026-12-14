package httpapi

import (
	"crypto/sha256"
	"crypto/subtle"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"concert-booking/server/internal/common"
)

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func requestLogger(logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		logger.Info("request",
			"method", r.Method,
			"path", r.URL.Path,
			"status", rec.status,
			"duration_ms", time.Since(start).Milliseconds(),
		)
	})
}

func recoverer(logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				logger.Error("panic", "value", v, "path", r.URL.Path)
				common.WriteError(w, http.StatusInternalServerError, common.CodeInternal, "internal server error")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// cors allows the listed origins. With no origins configured, it is a no-op:
// the frontend reaches the API same-origin through the Vite or nginx proxy.
func cors(origins []string, next http.Handler) http.Handler {
	if len(origins) == 0 {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Catalog responses are publicly cacheable, so a shared cache must key
		// them by origin, including requests that get no CORS headers.
		w.Header().Set("Vary", "Origin")
		if origin := r.Header.Get("Origin"); origin != "" && slices.Contains(origins, origin) {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Idempotency-Key, Authorization")
			w.Header().Set("Access-Control-Expose-Headers", "Idempotent-Replayed")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// MinAdminLoginKeyLength is the shortest ADMIN_LOGIN_KEY that enables the
// admin API.
const MinAdminLoginKeyLength = 12

// requireAdmin lets a request through only with "Authorization: Bearer
// <login key>". With a key that is unset or too short, the admin API does not
// exist: every request gets 404.
//
// The header is never logged. Both sides are hashed before comparing, so the
// comparison takes the same time whatever the key's length or content.
func requireAdmin(key string, next http.Handler) http.Handler {
	if len(key) < MinAdminLoginKeyLength {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			common.WriteError(w, http.StatusNotFound, common.CodeNotFound, "route not found")
		})
	}
	want := sha256.Sum256([]byte(key))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		sum := sha256.Sum256([]byte(got))
		if !ok || subtle.ConstantTimeCompare(sum[:], want[:]) != 1 {
			w.Header().Set("WWW-Authenticate", `Bearer realm="admin"`)
			common.WriteError(w, http.StatusUnauthorized, common.CodeUnauthorized, "A valid admin login key is required.")
			return
		}
		next.ServeHTTP(w, r)
	})
}

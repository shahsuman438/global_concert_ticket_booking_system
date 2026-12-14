package httpapi_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	. "concert-booking/server/internal/httpapi"
)

type fakePinger struct{ err error }

func (f fakePinger) Ping(context.Context) error { return f.err }

func testLogger() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func newTestRouter(d Deps) http.Handler {
	d.Logger = testLogger()
	if d.DB == nil {
		d.DB = fakePinger{}
	}
	return NewRouter(d)
}

func TestHealth(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want int
	}{
		{"db up", nil, http.StatusOK},
		{"db down", errors.New("down"), http.StatusServiceUnavailable},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			router := newTestRouter(Deps{DB: fakePinger{tc.err}})
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
			if rec.Code != tc.want {
				t.Fatalf("status = %d, want %d", rec.Code, tc.want)
			}
		})
	}
}

func TestUnknownRouteReturnsJSON404(t *testing.T) {
	router := newTestRouter(Deps{})
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/nope", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("content-type = %q", ct)
	}
}

type adminProbe struct{}

func (adminProbe) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/admin/probe", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
}

func TestAdminRoutesNeedTheLoginKey(t *testing.T) {
	const key = "test-login-key-01234"
	cases := []struct {
		name, configured, header string
		want                     int
	}{
		{"disabled", "", "Bearer " + key, http.StatusNotFound},
		{"key of 11 characters", key[:11], "Bearer " + key[:11], http.StatusNotFound},
		{"key of 12 characters", key[:12], "Bearer " + key[:12], http.StatusNoContent},
		{"no header", key, "", http.StatusUnauthorized},
		{"wrong key", key, "Bearer " + key[:19] + "x", http.StatusUnauthorized},
		{"prefix of key", key, "Bearer " + key[:12], http.StatusUnauthorized},
		{"not bearer", key, "Basic " + key, http.StatusUnauthorized},
		{"right key", key, "Bearer " + key, http.StatusNoContent},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			router := newTestRouter(Deps{AdminLoginKey: tc.configured, AdminControllers: []Controller{adminProbe{}}})
			req := httptest.NewRequest(http.MethodGet, "/api/admin/probe", nil)
			if tc.header != "" {
				req.Header.Set("Authorization", tc.header)
			}
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if rec.Code != tc.want {
				t.Fatalf("status = %d, want %d", rec.Code, tc.want)
			}
			if tc.want == http.StatusUnauthorized && rec.Header().Get("WWW-Authenticate") == "" {
				t.Fatal("401 without WWW-Authenticate")
			}
		})
	}
}

// A key that is too short is reported at startup, without the key itself.
func TestShortLoginKeyIsReported(t *testing.T) {
	var logs strings.Builder
	NewRouter(Deps{
		Logger:        slog.New(slog.NewTextHandler(&logs, nil)),
		DB:            fakePinger{},
		AdminLoginKey: "short-key",
	})
	if !strings.Contains(logs.String(), "ADMIN_LOGIN_KEY is too short") || strings.Contains(logs.String(), "short-key") {
		t.Fatalf("log = %q", logs.String())
	}
}

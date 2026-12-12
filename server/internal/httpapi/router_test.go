package httpapi

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"concert-booking/server/internal/booking"
	"concert-booking/server/internal/store"
)

type fakePinger struct{ err error }

func (f fakePinger) Ping(context.Context) error { return f.err }

type fakeEvents struct {
	events []store.Event
	err    error
}

func (f fakeEvents) ListEvents(context.Context) ([]store.Event, error) { return f.events, f.err }

func testLogger() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func newTestRouter(d Deps) http.Handler {
	d.Logger = testLogger()
	if d.DB == nil {
		d.DB = fakePinger{}
	}
	if d.Payments == nil {
		d.Payments = booking.LocalSimulator{}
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

func TestListEvents(t *testing.T) {
	t.Run("ok", func(t *testing.T) {
		router := newTestRouter(Deps{Events: fakeEvents{events: []store.Event{{ID: "e1", Name: "Show"}}}})
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/events", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d", rec.Code)
		}
	})
	t.Run("store error is a 500 with the error shape", func(t *testing.T) {
		router := newTestRouter(Deps{Events: fakeEvents{err: errors.New("boom")}})
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/events", nil))
		assertError(t, rec, http.StatusInternalServerError, booking.CodeInternal)
	})
}

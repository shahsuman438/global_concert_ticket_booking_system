package common_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	. "concert-booking/server/internal/common"
)

func TestEndpoint(t *testing.T) {
	boom := errors.New("boom")
	busy := &Error{Kind: KindBusy, Code: "BUSY", Message: "later"}
	cases := []struct {
		name      string
		decodeErr error
		callErr   error
		status    int
		body      string
		called    bool
		logged    bool
	}{
		{name: "success", status: http.StatusOK, body: `"in!"`, called: true},
		{name: "bad input", decodeErr: &Error{Kind: KindInvalid, Code: "BAD", Message: "no"}, status: http.StatusBadRequest, body: `"BAD"`},
		{name: "domain error", callErr: busy, status: http.StatusServiceUnavailable, body: `"BUSY"`, called: true},
		{name: "other error", callErr: boom, status: http.StatusInternalServerError, body: `"sorry"`, called: true, logged: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var logs bytes.Buffer
			called := false
			h := Create(Endpoint[string, string]{
				Decode: func(http.ResponseWriter, *http.Request) (string, error) { return "in", tc.decodeErr },
				Call: func(ctx context.Context, in string) (string, error) {
					called = true
					if _, ok := ctx.Deadline(); !ok {
						t.Error("no deadline")
					}
					return in + "!", tc.callErr
				},
				Respond:        func(w http.ResponseWriter, out string) { WriteJSON(w, http.StatusOK, out) },
				Timeout:        time.Second,
				Logger:         slog.New(slog.NewTextHandler(&logs, nil)),
				LogMessage:     "failed",
				FailureMessage: "sorry",
			})
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

			if rec.Code != tc.status || !strings.Contains(rec.Body.String(), tc.body) || called != tc.called {
				t.Fatalf("got %d %s, called=%v", rec.Code, rec.Body, called)
			}
			if (logs.Len() > 0) != tc.logged {
				t.Fatalf("logs = %q", logs.String())
			}
		})
	}
}

func TestStatusOf(t *testing.T) {
	want := map[Kind]int{
		KindInvalid: 400, KindNotFound: 404, KindConflict: 409, KindUnprocessable: 422, KindBusy: 503, 0: 500,
	}
	for kind, status := range want {
		if got := StatusOf(kind); got != status {
			t.Errorf("StatusOf(%d) = %d, want %d", kind, got, status)
		}
	}
}

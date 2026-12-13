package common_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"concert-booking/server/internal/common"
)

func TestRoutesByMethod(t *testing.T) {
	mux := http.NewServeMux()
	routes := common.Routes(mux)
	answer := func(status int) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) }
	}
	routes.Get("/things", answer(http.StatusOK))
	routes.Post("/things", answer(http.StatusCreated))

	for method, want := range map[string]int{
		http.MethodGet:    http.StatusOK,
		http.MethodPost:   http.StatusCreated,
		http.MethodDelete: http.StatusMethodNotAllowed,
	} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(method, "/things", nil))
		if rec.Code != want {
			t.Errorf("%s /things = %d, want %d", method, rec.Code, want)
		}
	}
}

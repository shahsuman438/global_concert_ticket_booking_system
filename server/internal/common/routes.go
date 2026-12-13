package common

import "net/http"

// Router registers routes by HTTP method, so that a controller's routes read as
// a table.
type Router struct {
	mux *http.ServeMux
}

// Routes returns a Router that adds its routes to mux.
func Routes(mux *http.ServeMux) Router {
	return Router{mux: mux}
}

// Get routes GET requests for path to h.
func (r Router) Get(path string, h http.HandlerFunc) {
	r.mux.HandleFunc(http.MethodGet+" "+path, h)
}

// Post routes POST requests for path to h.
func (r Router) Post(path string, h http.HandlerFunc) {
	r.mux.HandleFunc(http.MethodPost+" "+path, h)
}

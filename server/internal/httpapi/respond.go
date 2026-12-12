package httpapi

import (
	"encoding/json"
	"net/http"

	"concert-booking/server/internal/booking"
)

type errorBody struct {
	Error errorDetail `json:"error"`
}

type errorDetail struct {
	Code    string             `json:"code"`
	Message string             `json:"message"`
	Details []booking.Shortage `json:"details,omitempty"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeErrorDetail(w, status, errorDetail{Code: code, Message: message})
}

// writeErrorDetail sends an error. Errors are never cached.
func writeErrorDetail(w http.ResponseWriter, status int, detail errorDetail) {
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, status, errorBody{Error: detail})
}

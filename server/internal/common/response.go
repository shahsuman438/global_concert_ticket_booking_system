package common

import (
	"encoding/json"
	"net/http"
)

type errorBody struct {
	Error errorDetail `json:"error"`
}

type errorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Details any    `json:"details,omitempty"`
}

// StatusOf maps a kind of domain error to its HTTP status.
func StatusOf(k Kind) int {
	switch k {
	case KindInvalid:
		return http.StatusBadRequest
	case KindNotFound:
		return http.StatusNotFound
	case KindConflict:
		return http.StatusConflict
	case KindUnprocessable:
		return http.StatusUnprocessableEntity
	case KindBusy:
		return http.StatusServiceUnavailable
	default:
		return http.StatusInternalServerError
	}
}

// WriteJSON sends v as JSON with the given status.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// WriteNoStoreJSON sends v as JSON that no cache may keep, for responses that
// hold personal data or admin-only figures.
func WriteNoStoreJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Cache-Control", "no-store")
	WriteJSON(w, status, v)
}

// WriteError sends an error. Errors are never cached.
func WriteError(w http.ResponseWriter, status int, code, message string) {
	writeErrorDetail(w, status, errorDetail{Code: code, Message: message})
}

// WriteDomainError sends a domain error with the status of its kind.
func WriteDomainError(w http.ResponseWriter, e *Error) {
	if e.Kind == KindBusy {
		w.Header().Set("Retry-After", "1")
	}
	writeErrorDetail(w, StatusOf(e.Kind), errorDetail{Code: e.Code, Message: e.Message, Details: e.Details})
}

func writeErrorDetail(w http.ResponseWriter, status int, detail errorDetail) {
	w.Header().Set("Cache-Control", "no-store")
	WriteJSON(w, status, errorBody{Error: detail})
}

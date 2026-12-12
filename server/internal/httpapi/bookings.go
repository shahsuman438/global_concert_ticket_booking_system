package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"concert-booking/server/internal/booking"
)

const maxBookingBodyBytes = 1 << 20 // 1 MiB

// createBooking handles POST /api/bookings (spec §4).
func (h *handlers) createBooking(w http.ResponseWriter, r *http.Request) {
	var req booking.Request
	if err := decodeJSON(w, r, &req); err != nil {
		writeDomainError(w, booking.InvalidRequest("Request body must be a JSON object with eventId, items (tier and integer quantity), mockUserId and email."))
		return
	}
	req.IdempotencyKey = r.Header.Get("Idempotency-Key")
	req.Normalize()
	if err := req.Validate(); err != nil {
		h.writeErr(w, err)
		return
	}

	res, err := h.Bookings.Book(r.Context(), req, h.Payments)
	if err != nil {
		h.writeErr(w, err)
		return
	}

	if res.Replayed {
		w.Header().Set("Idempotent-Replayed", "true")
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(res.Status)
	_, _ = w.Write(res.Body)
}

// decodeJSON decodes exactly one JSON value. Unknown fields (such as a client
// price) are ignored on purpose: the server never trusts them.
func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBookingBodyBytes))
	if err := dec.Decode(dst); err != nil {
		return err
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return errors.New("unexpected data after JSON body")
	}
	return nil
}

// writeErr sends a domain error with its status, and anything else as a 500.
func (h *handlers) writeErr(w http.ResponseWriter, err error) {
	var de *booking.Error
	if errors.As(err, &de) {
		writeDomainError(w, de)
		return
	}
	h.Logger.Error("booking failed", "error", err)
	writeError(w, http.StatusInternalServerError, booking.CodeInternal, "Something went wrong. No tickets were booked; please try again.")
}

func writeDomainError(w http.ResponseWriter, e *booking.Error) {
	if e.Status == http.StatusServiceUnavailable {
		w.Header().Set("Retry-After", "1")
	}
	writeErrorDetail(w, e.Status, errorDetail{Code: e.Code, Message: e.Message, Details: e.Details})
}

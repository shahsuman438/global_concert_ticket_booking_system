package booking

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"

	"concert-booking/server/internal/common"
)

const maxBookingBodyBytes = 1 << 20 // 1 MiB

// Controller serves the booking routes.
type Controller struct {
	service Service
	logger  *slog.Logger
}

// NewController returns a controller for bookings.
func NewController(s Service, logger *slog.Logger) *Controller {
	return &Controller{service: s, logger: logger}
}

// Register adds the booking routes to mux.
func (c *Controller) Register(mux *http.ServeMux) {
	routes := common.Routes(mux)
	routes.Post("/api/bookings", c.createBooking())
}

// createBooking godoc
//
//	@Summary		Book tickets
//	@Description	All-or-nothing across tiers: 1-3 distinct tiers, at most 10 tickets. Sending the same request with the same Idempotency-Key returns the original 201 or 402. Prices come from the server. "tier" and "quantity" are the first release's form; send them or "items", not both.
//	@Tags			bookings
//	@Accept			json
//	@Produce		json
//	@Param			Idempotency-Key	header		string	true	"1-255 printable ASCII characters; reuse only to retry the same request"
//	@Param			request			body		Request	true	"Booking details"
//	@Success		201				{object}	confirmedBody
//	@Header			201				{string}	Idempotent-Replayed	"true when the stored response of an earlier request is returned"
//	@Failure		400				{object}	common.errorBody	"INVALID_REQUEST, MISSING_IDEMPOTENCY_KEY or INVALID_IDEMPOTENCY_KEY"
//	@Failure		402				{object}	paymentFailedBody	"PAYMENT_FAILED: no tickets consumed"
//	@Header			402				{string}	Idempotent-Replayed	"true when replayed"
//	@Failure		404				{object}	common.errorBody	"EVENT_NOT_FOUND"
//	@Failure		409				{object}	common.errorBody	"INSUFFICIENT_INVENTORY (details lists each short tier) or EVENT_CLOSED"
//	@Failure		422				{object}	common.errorBody	"IDEMPOTENCY_KEY_REUSED"
//	@Failure		500				{object}	common.errorBody	"INTERNAL_ERROR: outcome unknown, retry with the same key"
//	@Failure		503				{object}	common.errorBody	"SERVICE_BUSY: retry with the same key after Retry-After"
//	@Router			/api/bookings [post]
func (c *Controller) createBooking() http.HandlerFunc {
	return common.Create(common.Endpoint[Request, Result]{
		Decode: decodeRequest,
		Call: func(ctx context.Context, req Request) (Result, error) {
			return c.service.Book(ctx, req, EncodeResponse)
		},
		Respond:        writeResult,
		Logger:         c.logger,
		LogMessage:     "booking failed",
		FailureMessage: "Something went wrong. No tickets were booked; please try again.",
	})
}

// decodeRequest reads exactly one JSON value and validates it. Unknown fields
// (such as a client price) are ignored on purpose: the server never trusts them.
func decodeRequest(w http.ResponseWriter, r *http.Request) (Request, error) {
	var req Request
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBookingBodyBytes))
	if dec.Decode(&req) != nil || !errors.Is(dec.Decode(&struct{}{}), io.EOF) {
		return Request{}, InvalidRequest("Request body must be a JSON object with eventId, items (tier and integer quantity), mockUserId and email.")
	}
	req.IdempotencyKey = r.Header.Get("Idempotency-Key")
	req.Normalize()
	return req, req.Validate()
}

type confirmedBody struct {
	Booking Booking `json:"booking"`
}

type paymentFailedBody struct {
	Error   errorDetail `json:"error"`
	Booking Booking     `json:"booking"`
}

type errorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// EncodeResponse is the Encoder that chooses the status and body of a finished booking.
func EncodeResponse(b Booking) (int, []byte, error) {
	status := http.StatusCreated
	var body any = confirmedBody{Booking: b}
	if b.Status == StatusPaymentFailed {
		status = http.StatusPaymentRequired
		body = paymentFailedBody{
			Error:   errorDetail{Code: CodePaymentFailed, Message: "The payment was declined. No tickets were booked."},
			Booking: b,
		}
	}
	raw, err := json.Marshal(body)
	return status, raw, err
}

// writeResult sends the stored bytes unchanged.
func writeResult(w http.ResponseWriter, res Result) {
	if res.Replayed {
		w.Header().Set("Idempotent-Replayed", "true")
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(res.Status)
	_, _ = w.Write(res.Body)
}

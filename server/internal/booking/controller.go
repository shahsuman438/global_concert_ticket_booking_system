package booking

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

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
//	@Description	All-or-nothing across tiers: 1-10 distinct ticket categories of the event, at most 10 tickets. Sending the same request with the same Idempotency-Key returns the original 201 or 402. Prices come from the server. "tier" and "quantity" are the first release's form; send them or "items", not both.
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

// ─── Administration ──────────────────────────────────────────────────────────

const (
	maxSearchBodyBytes = 16 << 10 // 16 KiB
	adminReadTimeout   = 2 * time.Second
)

type searchBody struct {
	Bookings   []AdminBooking `json:"bookings"`
	NextCursor *string        `json:"nextCursor"`
}

type adminBookingBody struct {
	Booking AdminBooking `json:"booking"`
}

// searchCursor marks where the next page starts. It travels in request
// bodies only.
type searchCursor struct {
	CreatedAt time.Time `json:"c"`
	ID        string    `json:"i"`
	// Filters fingerprints the search the cursor belongs to.
	Filters string `json:"f"`
}

// AdminController serves the admin booking routes. They are mounted behind
// the admin login key check. Their responses hold emails, so nothing is cached.
type AdminController struct {
	service AdminService
	logger  *slog.Logger
}

// NewAdminController returns a controller for the admin booking pages.
func NewAdminController(s AdminService, logger *slog.Logger) *AdminController {
	return &AdminController{service: s, logger: logger}
}

// Register adds the admin booking routes to mux.
func (c *AdminController) Register(mux *http.ServeMux) {
	routes := common.Routes(mux)
	routes.Post("/api/admin/bookings/search", c.search())
	routes.Get("/api/admin/bookings/{id}", c.get())
}

// searchBookings godoc
//
//	@Summary		List and search bookings (admin)
//	@Description	Newest first. query matches a whole booking ID, the start of one (4+ hex digits) or part of an email (3+ characters), ignoring case. A POST, so that emails stay out of URLs and logs. Not cached.
//	@Tags			admin
//	@Accept			json
//	@Produce		json
//	@Security		AdminLoginKey
//	@Param			request	body		SearchRequest	true	"Filters; all optional. limit 1-100, default 20"
//	@Success		200		{object}	searchBody
//	@Failure		400		{object}	common.errorBody	"INVALID_REQUEST"
//	@Failure		401		{object}	common.errorBody	"UNAUTHORIZED"
//	@Failure		500		{object}	common.errorBody	"INTERNAL_ERROR"
//	@Router			/api/admin/bookings/search [post]
func (c *AdminController) search() http.HandlerFunc {
	return common.Get(common.Endpoint[SearchFilter, searchResult]{
		Decode: decodeSearch,
		Call: func(ctx context.Context, f SearchFilter) (searchResult, error) {
			page, err := c.service.Search(ctx, f)
			return searchResult{filter: f, page: page}, err
		},
		Respond:        writeSearch,
		Timeout:        adminReadTimeout,
		Logger:         c.logger,
		LogMessage:     "search bookings",
		FailureMessage: "could not load bookings",
	})
}

// getAdminBooking godoc
//
//	@Summary		Get one booking with its event, for printing (admin)
//	@Tags			admin
//	@Produce		json
//	@Security		AdminLoginKey
//	@Param			id	path		string	true	"Booking ID"	format(uuid)
//	@Success		200	{object}	adminBookingBody
//	@Failure		401	{object}	common.errorBody	"UNAUTHORIZED"
//	@Failure		404	{object}	common.errorBody	"BOOKING_NOT_FOUND"
//	@Failure		500	{object}	common.errorBody	"INTERNAL_ERROR"
//	@Router			/api/admin/bookings/{id} [get]
func (c *AdminController) get() http.HandlerFunc {
	return common.GetBy(common.Endpoint[string, AdminBooking]{
		Decode: func(_ http.ResponseWriter, r *http.Request) (string, error) {
			id := strings.ToLower(r.PathValue("id"))
			if !common.IsUUID(id) {
				return "", ErrBookingNotFound
			}
			return id, nil
		},
		Call: c.service.Get,
		Respond: func(w http.ResponseWriter, b AdminBooking) {
			common.WriteNoStoreJSON(w, http.StatusOK, adminBookingBody{Booking: b})
		},
		Timeout:        adminReadTimeout,
		Logger:         c.logger,
		LogMessage:     "get admin booking",
		FailureMessage: "could not load the booking",
	})
}

type searchResult struct {
	filter SearchFilter
	page   SearchPage
}

func decodeSearch(w http.ResponseWriter, r *http.Request) (SearchFilter, error) {
	var req SearchRequest
	if !common.DecodeJSON(w, r, maxSearchBodyBytes, &req) {
		return SearchFilter{}, InvalidRequest("Request body must be a JSON object with optional eventId, query, status, limit and cursor.")
	}
	req.Normalize()
	f, err := req.Filter()
	if err != nil {
		return f, err
	}
	f.Search = searchFingerprint(req)
	if req.Cursor != "" {
		c, ok := decodeSearchCursor(req.Cursor)
		if !ok || c.Filters != f.Search {
			return f, InvalidRequest("cursor is not valid for this search.")
		}
		f.After = &SearchPosition{CreatedAt: c.CreatedAt, ID: c.ID}
	}
	return f, nil
}

func writeSearch(w http.ResponseWriter, res searchResult) {
	body := searchBody{Bookings: res.page.Bookings}
	if body.Bookings == nil {
		body.Bookings = []AdminBooking{}
	}
	if n := len(body.Bookings); res.page.More && n > 0 {
		last := body.Bookings[n-1]
		next := encodeSearchCursor(searchCursor{CreatedAt: last.CreatedAt, ID: last.ID, Filters: res.filter.Search})
		body.NextCursor = &next
	}
	common.WriteNoStoreJSON(w, http.StatusOK, body)
}

// searchFingerprint identifies a search, not its page size or position. It is
// a hash, so a cursor does not reveal the query.
func searchFingerprint(r SearchRequest) string {
	sum := sha256.Sum256([]byte(r.EventID + "\x00" + r.Status + "\x00" + strings.ToLower(r.Query)))
	return hex.EncodeToString(sum[:8])
}

func encodeSearchCursor(c searchCursor) string {
	raw, _ := json.Marshal(c) // a time and two strings always marshal
	return base64.RawURLEncoding.EncodeToString(raw)
}

func decodeSearchCursor(s string) (searchCursor, bool) {
	var c searchCursor
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil || json.Unmarshal(raw, &c) != nil || c.CreatedAt.IsZero() || !common.IsUUID(c.ID) {
		return searchCursor{}, false
	}
	return c, true
}

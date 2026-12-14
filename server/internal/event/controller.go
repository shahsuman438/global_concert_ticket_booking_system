package event

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"concert-booking/server/internal/common"
)

const (
	defaultPageSize = 20
	maxPageSize     = 50
	maxQueryLength  = 100
	readTimeout     = 2 * time.Second

	// The list may be served slightly stale, which also covers short outages.
	listCacheControl = "public, max-age=15, stale-while-revalidate=30, stale-if-error=300"
	// A CDN absorbs on-sale spikes for 2 s; browsers always revalidate, so
	// availability is fresh after a booking.
	detailCacheControl = "public, max-age=0, s-maxage=2"
)

type eventList struct {
	Events     []Summary `json:"events"`
	NextCursor *string   `json:"nextCursor"`
}

type eventBody struct {
	Event Event `json:"event"`
}

// cursor marks where the next page starts. It is opaque to clients, and holds
// all paging state so that any API instance can serve any page.
type cursor struct {
	StartsAt time.Time `json:"s"`
	ID       string    `json:"i"`
	// Filters fingerprints the search the cursor belongs to.
	Filters string `json:"f"`
}

// Controller serves the catalog routes.
type Controller struct {
	service Service
	logger  *slog.Logger
}

// NewController returns a controller for the catalog.
func NewController(s Service, logger *slog.Logger) *Controller {
	return &Controller{service: s, logger: logger}
}

// Register adds the catalog routes to mux.
func (c *Controller) Register(mux *http.ServeMux) {
	routes := common.Routes(mux)
	routes.Get("/api/events", c.listEvents())
	routes.Get("/api/events/{id}", c.getEvent())
}

// listEvents godoc
//
//	@Summary		List upcoming events
//	@Description	Soonest first. Cacheable, so availability may be slightly stale.
//	@Tags			events
//	@Produce		json
//	@Param			limit			query		int		false	"Page size"	minimum(1)	maximum(50)	default(20)
//	@Param			cursor			query		string	false	"nextCursor of the previous page; belongs to one set of filters"
//	@Param			q				query		string	false	"Case-insensitive part of the event name"	maxlength(100)
//	@Param			startsFrom		query		string	false	"Inclusive lower bound on the start time (RFC 3339)"	format(date-time)
//	@Param			startsBefore	query		string	false	"Exclusive upper bound on the start time (RFC 3339)"	format(date-time)
//	@Success		200				{object}	eventList
//	@Header			200				{string}	Cache-Control	"How long the page may be cached"
//	@Failure		400				{object}	common.errorBody	"INVALID_REQUEST"
//	@Failure		500				{object}	common.errorBody	"INTERNAL_ERROR"
//	@Router			/api/events [get]
func (c *Controller) listEvents() http.HandlerFunc {
	return common.Get(common.Endpoint[Filter, listing]{
		Decode: func(_ http.ResponseWriter, r *http.Request) (Filter, error) {
			return parseFilter(r.URL.Query())
		},
		Call: func(ctx context.Context, f Filter) (listing, error) {
			page, err := c.service.List(ctx, f)
			return listing{filter: f, page: page}, err
		},
		Respond:        writeList,
		Timeout:        readTimeout,
		Logger:         c.logger,
		LogMessage:     "list events",
		FailureMessage: "could not load events",
	})
}

// getEvent godoc
//
//	@Summary		Get one event
//	@Description	Tiers with prices in integer cents and remaining quantities. Past events are returned too.
//	@Tags			events
//	@Produce		json
//	@Param			id	path		string	true	"Event ID"	format(uuid)
//	@Success		200	{object}	eventBody
//	@Header			200	{string}	Cache-Control	"How long the event may be cached"
//	@Failure		404	{object}	common.errorBody	"EVENT_NOT_FOUND"
//	@Failure		500	{object}	common.errorBody	"INTERNAL_ERROR"
//	@Router			/api/events/{id} [get]
func (c *Controller) getEvent() http.HandlerFunc {
	return common.GetBy(common.Endpoint[string, Event]{
		Decode:         parseID,
		Call:           c.service.Get,
		Respond:        writeEvent,
		Timeout:        readTimeout,
		Logger:         c.logger,
		LogMessage:     "get event",
		FailureMessage: "could not load the event",
	})
}

// listing is a page together with the search it belongs to, which the next
// cursor must record.
type listing struct {
	filter Filter
	page   Page
}

func writeList(w http.ResponseWriter, l listing) {
	events := l.page.Events
	body := eventList{Events: events}
	if body.Events == nil {
		body.Events = []Summary{}
	}
	if l.page.More && len(events) > 0 {
		last := events[len(events)-1]
		next := encodeCursor(cursor{StartsAt: last.StartsAt, ID: last.ID, Filters: fingerprint(l.filter)})
		body.NextCursor = &next
	}
	w.Header().Set("Cache-Control", listCacheControl)
	common.WriteJSON(w, http.StatusOK, body)
}

func writeEvent(w http.ResponseWriter, e Event) {
	w.Header().Set("Cache-Control", detailCacheControl)
	common.WriteJSON(w, http.StatusOK, eventBody{Event: e})
}

func parseID(_ http.ResponseWriter, r *http.Request) (string, error) {
	id := strings.ToLower(r.PathValue("id"))
	if !common.IsUUID(id) {
		return "", ErrNotFound
	}
	return id, nil
}

func invalid(format string, args ...any) *common.Error {
	return &common.Error{Kind: common.KindInvalid, Code: common.CodeInvalidRequest, Message: fmt.Sprintf(format, args...)}
}

// parseFilter validates the list's query parameters. Empty parameters are
// treated as absent.
func parseFilter(params url.Values) (Filter, error) {
	f := Filter{Limit: defaultPageSize}

	if v := params.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > maxPageSize {
			return f, invalid("limit must be a number from 1 to %d.", maxPageSize)
		}
		f.Limit = n
	}

	f.Query = strings.TrimSpace(params.Get("q"))
	// PostgreSQL text cannot hold invalid UTF-8 or a NUL byte.
	if !utf8.ValidString(f.Query) || strings.ContainsRune(f.Query, 0) ||
		utf8.RuneCountInString(f.Query) > maxQueryLength {
		return f, invalid("q must be text of at most %d characters.", maxQueryLength)
	}

	for _, p := range []struct {
		name string
		dst  **time.Time
	}{{"startsFrom", &f.StartsFrom}, {"startsBefore", &f.StartsUntil}} {
		v := params.Get(p.name)
		if v == "" {
			continue
		}
		at, err := time.Parse(time.RFC3339, v)
		if err != nil {
			return f, invalid("%s must be an RFC 3339 date and time.", p.name)
		}
		*p.dst = &at
	}

	if v := params.Get("cursor"); v != "" {
		c, ok := decodeCursor(v)
		if !ok || c.Filters != fingerprint(f) {
			return f, invalid("cursor is not valid for this search.")
		}
		f.After = &Position{StartsAt: c.StartsAt, ID: c.ID}
	}
	return f, nil
}

// fingerprint identifies the search filters, not the page size or position.
func fingerprint(f Filter) string {
	instant := func(t *time.Time) string {
		if t == nil {
			return ""
		}
		return t.UTC().Format(time.RFC3339Nano)
	}
	sum := sha256.Sum256([]byte(strings.ToLower(f.Query) + "\x00" + instant(f.StartsFrom) + "\x00" + instant(f.StartsUntil)))
	return hex.EncodeToString(sum[:8])
}

func encodeCursor(c cursor) string {
	raw, _ := json.Marshal(c) // a time and two strings always marshal
	return base64.RawURLEncoding.EncodeToString(raw)
}

func decodeCursor(s string) (cursor, bool) {
	var c cursor
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil || json.Unmarshal(raw, &c) != nil || c.StartsAt.IsZero() || !common.IsUUID(c.ID) {
		return cursor{}, false
	}
	return c, true
}

// ─── Administration ──────────────────────────────────────────────────────────

const (
	maxCreateBodyBytes = 64 << 10 // 64 KiB
	// adminFilterScope keeps admin and catalog cursors apart: their orders differ.
	adminFilterScope = "admin"
)

type adminEventList struct {
	Events     []AdminEvent `json:"events"`
	NextCursor *string      `json:"nextCursor"`
}

type adminEventBody struct {
	Event AdminEventDetail `json:"event"`
}

// AdminController serves the event administration routes. They are mounted
// behind the admin login key check, and nothing they send is cached.
type AdminController struct {
	service AdminService
	logger  *slog.Logger
}

// NewAdminController returns a controller for event administration.
func NewAdminController(s AdminService, logger *slog.Logger) *AdminController {
	return &AdminController{service: s, logger: logger}
}

// Register adds the event administration routes to mux.
func (c *AdminController) Register(mux *http.ServeMux) {
	routes := common.Routes(mux)
	routes.Get("/api/admin/events", c.listEvents())
	routes.Get("/api/admin/events/{id}", c.getEvent())
	routes.Post("/api/admin/events", c.createEvent())
}

// listAdminEvents godoc
//
//	@Summary		List all events with sales figures (admin)
//	@Description	Latest first, past events included. Not cached.
//	@Tags			admin
//	@Produce		json
//	@Security		AdminLoginKey
//	@Param			limit	query		int		false	"Page size"	minimum(1)	maximum(50)	default(20)
//	@Param			cursor	query		string	false	"nextCursor of the previous page; belongs to one search"
//	@Param			q		query		string	false	"Case-insensitive part of the event name"	maxlength(100)
//	@Success		200		{object}	adminEventList
//	@Failure		400		{object}	common.errorBody	"INVALID_REQUEST"
//	@Failure		401		{object}	common.errorBody	"UNAUTHORIZED"
//	@Failure		500		{object}	common.errorBody	"INTERNAL_ERROR"
//	@Router			/api/admin/events [get]
func (c *AdminController) listEvents() http.HandlerFunc {
	return common.Get(common.Endpoint[AdminFilter, adminListing]{
		Decode: func(_ http.ResponseWriter, r *http.Request) (AdminFilter, error) {
			return parseAdminFilter(r.URL.Query())
		},
		Call: func(ctx context.Context, f AdminFilter) (adminListing, error) {
			page, err := c.service.List(ctx, f)
			return adminListing{filter: f, page: page}, err
		},
		Respond:        writeAdminList,
		Timeout:        readTimeout,
		Logger:         c.logger,
		LogMessage:     "list admin events",
		FailureMessage: "could not load events",
	})
}

// getAdminEvent godoc
//
//	@Summary		Get one event with figures per ticket category (admin)
//	@Tags			admin
//	@Produce		json
//	@Security		AdminLoginKey
//	@Param			id	path		string	true	"Event ID"	format(uuid)
//	@Success		200	{object}	adminEventBody
//	@Failure		401	{object}	common.errorBody	"UNAUTHORIZED"
//	@Failure		404	{object}	common.errorBody	"EVENT_NOT_FOUND"
//	@Failure		500	{object}	common.errorBody	"INTERNAL_ERROR"
//	@Router			/api/admin/events/{id} [get]
func (c *AdminController) getEvent() http.HandlerFunc {
	return common.GetBy(common.Endpoint[string, AdminEventDetail]{
		Decode: parseID,
		Call:   c.service.Get,
		Respond: func(w http.ResponseWriter, e AdminEventDetail) {
			common.WriteNoStoreJSON(w, http.StatusOK, adminEventBody{Event: e})
		},
		Timeout:        readTimeout,
		Logger:         c.logger,
		LogMessage:     "get admin event",
		FailureMessage: "could not load the event",
	})
}

// createEvent godoc
//
//	@Summary		Create an event and its ticket categories (admin)
//	@Description	The client generates the ID once per form: sending the same event again returns 200 with the stored event, and different details with that ID are 409. startsAtLocal is the wall-clock time at the venue in timeZone. Prices are integer cents.
//	@Tags			admin
//	@Accept			json
//	@Produce		json
//	@Security		AdminLoginKey
//	@Param			request	body		CreateRequest	true	"The event"
//	@Success		201		{object}	adminEventBody	"Created"
//	@Success		200		{object}	adminEventBody	"Already created with this ID"
//	@Failure		400		{object}	common.errorBody	"INVALID_REQUEST"
//	@Failure		401		{object}	common.errorBody	"UNAUTHORIZED"
//	@Failure		409		{object}	common.errorBody	"EVENT_EXISTS"
//	@Failure		500		{object}	common.errorBody	"INTERNAL_ERROR"
//	@Router			/api/admin/events [post]
func (c *AdminController) createEvent() http.HandlerFunc {
	return common.Create(common.Endpoint[NewEvent, Created]{
		Decode: func(w http.ResponseWriter, r *http.Request) (NewEvent, error) {
			var req CreateRequest
			if !common.DecodeJSON(w, r, maxCreateBodyBytes, &req) {
				return NewEvent{}, invalid("Request body must be a JSON object with id, name, venue, startsAtLocal, timeZone and categories.")
			}
			req.Normalize()
			return req.Validate(c.service.Now())
		},
		Call: c.service.Create,
		Respond: func(w http.ResponseWriter, res Created) {
			status := http.StatusOK
			if res.Created {
				status = http.StatusCreated
			}
			common.WriteNoStoreJSON(w, status, adminEventBody{Event: res.Event})
		},
		Logger:         c.logger,
		LogMessage:     "create event",
		FailureMessage: "could not create the event",
	})
}

type adminListing struct {
	filter AdminFilter
	page   AdminPage
}

func writeAdminList(w http.ResponseWriter, l adminListing) {
	body := adminEventList{Events: l.page.Events}
	if body.Events == nil {
		body.Events = []AdminEvent{}
	}
	if n := len(body.Events); l.page.More && n > 0 {
		last := body.Events[n-1]
		next := encodeCursor(cursor{StartsAt: last.StartsAt, ID: last.ID, Filters: adminFingerprint(l.filter)})
		body.NextCursor = &next
	}
	common.WriteNoStoreJSON(w, http.StatusOK, body)
}

func parseAdminFilter(params url.Values) (AdminFilter, error) {
	catalog, err := parseFilter(url.Values{"limit": params["limit"], "q": params["q"]})
	if err != nil {
		return AdminFilter{}, err
	}
	f := AdminFilter{Query: catalog.Query, Limit: catalog.Limit}
	if v := params.Get("cursor"); v != "" {
		c, ok := decodeCursor(v)
		if !ok || c.Filters != adminFingerprint(f) {
			return f, invalid("cursor is not valid for this search.")
		}
		f.After = &Position{StartsAt: c.StartsAt, ID: c.ID}
	}
	return f, nil
}

func adminFingerprint(f AdminFilter) string {
	return fingerprint(Filter{Query: adminFilterScope + "\x00" + f.Query})
}

package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"concert-booking/server/internal/booking"
	"concert-booking/server/internal/store"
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

var errUnknownEvent = &booking.Error{
	Status: http.StatusNotFound, Code: booking.CodeEventNotFound, Message: "The event does not exist.",
}

type eventList struct {
	Events     []store.EventSummary `json:"events"`
	NextCursor *string              `json:"nextCursor"`
}

// cursor marks where the next page starts. It is opaque to clients, and holds
// all paging state so that any API instance can serve any page.
type cursor struct {
	StartsAt time.Time `json:"s"`
	ID       string    `json:"i"`
	// Filters fingerprints the search the cursor belongs to.
	Filters string `json:"f"`
}

func (h *handlers) listEvents(w http.ResponseWriter, r *http.Request) {
	filter, err := parseEventFilter(r.URL.Query())
	if err != nil {
		h.writeErr(w, err)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), readTimeout)
	defer cancel()
	events, more, err := h.Events.ListEvents(ctx, filter)
	if err != nil {
		h.Logger.Error("list events", "error", err)
		writeError(w, http.StatusInternalServerError, booking.CodeInternal, "could not load events")
		return
	}

	body := eventList{Events: events}
	if body.Events == nil {
		body.Events = []store.EventSummary{}
	}
	if more && len(events) > 0 {
		last := events[len(events)-1]
		next := encodeCursor(cursor{StartsAt: last.StartsAt, ID: last.ID, Filters: fingerprint(filter)})
		body.NextCursor = &next
	}
	w.Header().Set("Cache-Control", listCacheControl)
	writeJSON(w, http.StatusOK, body)
}

func (h *handlers) getEvent(w http.ResponseWriter, r *http.Request) {
	id := strings.ToLower(r.PathValue("id"))
	if !booking.IsUUID(id) {
		writeDomainError(w, errUnknownEvent)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), readTimeout)
	defer cancel()
	event, err := h.Events.GetEvent(ctx, id)
	if errors.Is(err, booking.ErrEventNotFound) {
		writeDomainError(w, errUnknownEvent)
		return
	}
	if err != nil {
		h.Logger.Error("get event", "error", err)
		writeError(w, http.StatusInternalServerError, booking.CodeInternal, "could not load the event")
		return
	}
	w.Header().Set("Cache-Control", detailCacheControl)
	writeJSON(w, http.StatusOK, map[string]any{"event": event})
}

// parseEventFilter validates the list's query parameters. Empty parameters are
// treated as absent.
func parseEventFilter(params url.Values) (store.EventFilter, error) {
	f := store.EventFilter{Limit: defaultPageSize}

	if v := params.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > maxPageSize {
			return f, booking.InvalidRequest("limit must be a number from 1 to %d.", maxPageSize)
		}
		f.Limit = n
	}

	f.Query = strings.TrimSpace(params.Get("q"))
	// PostgreSQL text cannot hold invalid UTF-8 or a NUL byte.
	if !utf8.ValidString(f.Query) || strings.ContainsRune(f.Query, 0) ||
		utf8.RuneCountInString(f.Query) > maxQueryLength {
		return f, booking.InvalidRequest("q must be text of at most %d characters.", maxQueryLength)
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
			return f, booking.InvalidRequest("%s must be an RFC 3339 date and time.", p.name)
		}
		*p.dst = &at
	}

	if v := params.Get("cursor"); v != "" {
		c, ok := decodeCursor(v)
		if !ok || c.Filters != fingerprint(f) {
			return f, booking.InvalidRequest("cursor is not valid for this search.")
		}
		f.After = &store.EventPosition{StartsAt: c.StartsAt, ID: c.ID}
	}
	return f, nil
}

// fingerprint identifies the search filters, not the page size or position.
func fingerprint(f store.EventFilter) string {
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
	if err != nil || json.Unmarshal(raw, &c) != nil || c.StartsAt.IsZero() || !booking.IsUUID(c.ID) {
		return cursor{}, false
	}
	return c, true
}

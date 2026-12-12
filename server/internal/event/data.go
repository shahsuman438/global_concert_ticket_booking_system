// Package event is the read-only event catalog.
package event

import (
	"context"
	"time"

	"concert-booking/server/internal/common"
)

// Tier is one ticket tier of an event and what is left of it.
type Tier struct {
	Tier              string `json:"tier"`
	DisplayName       string `json:"displayName"`
	PriceCents        int    `json:"priceCents"`
	TotalQuantity     int    `json:"totalQuantity"`
	AvailableQuantity int    `json:"availableQuantity"`
}

// Event is a concert with its tiers, highest price first.
type Event struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Venue    string    `json:"venue"`
	StartsAt time.Time `json:"startsAt"`
	Tiers    []Tier    `json:"tiers"`
}

// Summary is one entry of the event list.
type Summary struct {
	Event
	// MinPriceCents is 0 for an event with no tickets on sale.
	MinPriceCents int    `json:"minPriceCents"`
	Availability  string `json:"availability"`
}

const (
	AvailabilityAvailable = "available"
	AvailabilityFewLeft   = "few_left"
	AvailabilitySoldOut   = "sold_out"
)

// Position is an event's place in the list order.
type Position struct {
	StartsAt time.Time
	ID       string
}

// Filter selects a page of future events. Zero values mean no filter.
type Filter struct {
	// Query is a case-insensitive substring of the event name.
	Query       string
	StartsFrom  *time.Time // inclusive
	StartsUntil *time.Time // exclusive
	After       *Position
	Limit       int
}

// Page is one page of the event list.
type Page struct {
	Events []Summary
	// More reports whether another page follows.
	More bool
}

// ErrNotFound is returned for an unknown event.
var ErrNotFound = &common.Error{
	Kind: common.KindNotFound, Code: common.CodeEventNotFound, Message: "The event does not exist.",
}

// Repository reads the stored catalog.
type Repository interface {
	// ListEvents returns future events matching f, ordered by (start time,
	// ID). It returns up to f.Limit+1 of them: the extra one tells the caller
	// that another page follows.
	ListEvents(ctx context.Context, f Filter) ([]Event, error)
	// GetEvent returns one event, or ErrNotFound.
	GetEvent(ctx context.Context, id string) (Event, error)
}

// Service is the catalog's business logic.
type Service interface {
	// List returns a page of at most f.Limit future events.
	List(ctx context.Context, f Filter) (Page, error)
	// Get returns one event, including one that has already started.
	Get(ctx context.Context, id string) (Event, error)
}

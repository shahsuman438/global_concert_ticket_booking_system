package event

import (
	"context"

	"concert-booking/server/internal/tier"
)

type service struct {
	repo Repository
}

// NewService returns the catalog service.
func NewService(repo Repository) Service {
	return &service{repo: repo}
}

// List returns a page of events. Quantities are a point-in-time snapshot.
func (s *service) List(ctx context.Context, f Filter) (Page, error) {
	events, err := s.repo.ListEvents(ctx, f)
	if err != nil {
		return Page{}, err
	}
	page := Page{More: len(events) > f.Limit}
	if page.More {
		events = events[:f.Limit]
	}
	page.Events = make([]Summary, len(events))
	for i, e := range events {
		nameTiers(e)
		page.Events[i] = summarize(e)
	}
	return page, nil
}

func (s *service) Get(ctx context.Context, id string) (Event, error) {
	e, err := s.repo.GetEvent(ctx, id)
	if err != nil {
		return Event{}, err
	}
	nameTiers(e)
	return e, nil
}

func nameTiers(e Event) {
	for i := range e.Tiers {
		e.Tiers[i].DisplayName = tier.DisplayName(e.Tiers[i].Tier)
	}
}

// summarize derives the list fields from an event's tiers. "Few left" means
// 10% or less of all its seats remain.
func summarize(e Event) Summary {
	s := Summary{Event: e, Availability: AvailabilityAvailable}
	total, available := 0, 0
	for _, t := range e.Tiers {
		total += t.TotalQuantity
		available += t.AvailableQuantity
		if s.MinPriceCents == 0 || t.PriceCents < s.MinPriceCents {
			s.MinPriceCents = t.PriceCents
		}
	}
	switch {
	case available == 0:
		s.Availability = AvailabilitySoldOut
	case available*10 <= total:
		s.Availability = AvailabilityFewLeft
	}
	return s
}

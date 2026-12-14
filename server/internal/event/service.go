package event

import (
	"context"
	"time"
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
		page.Events[i] = summarize(e)
	}
	return page, nil
}

func (s *service) Get(ctx context.Context, id string) (Event, error) {
	return s.repo.GetEvent(ctx, id)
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

type adminService struct {
	repo AdminRepository
	now  func() time.Time
}

// NewAdminService returns the event administration service. now gives the
// current time; pass time.Now outside tests.
func NewAdminService(repo AdminRepository, now func() time.Time) AdminService {
	return &adminService{repo: repo, now: now}
}

func (s *adminService) Now() time.Time { return s.now() }

// Create stores the event once. Sending the same event again with its ID
// returns it as stored; sending different details with that ID is a conflict.
func (s *adminService) Create(ctx context.Context, e NewEvent) (Created, error) {
	inserted, err := s.repo.InsertEvent(ctx, e)
	if err != nil {
		return Created{}, err
	}
	if !inserted {
		stored, err := s.repo.StoredEvent(ctx, e.ID)
		if err != nil {
			return Created{}, err
		}
		if !sameEvent(stored, e) {
			return Created{}, ErrEventExists
		}
	}
	detail, err := s.repo.AdminEvent(ctx, e.ID)
	if err != nil {
		return Created{}, err
	}
	return Created{Event: detail, Created: inserted}, nil
}

func (s *adminService) List(ctx context.Context, f AdminFilter) (AdminPage, error) {
	events, err := s.repo.ListAdminEvents(ctx, f)
	if err != nil {
		return AdminPage{}, err
	}
	page := AdminPage{Events: events, More: len(events) > f.Limit}
	if page.More {
		page.Events = events[:f.Limit]
	}
	return page, nil
}

func (s *adminService) Get(ctx context.Context, id string) (AdminEventDetail, error) {
	return s.repo.AdminEvent(ctx, id)
}

// sameEvent reports whether two events have the same details. Categories are
// compared by code, in any order.
func sameEvent(a, b NewEvent) bool {
	if a.ID != b.ID || a.Name != b.Name || a.Venue != b.Venue || a.TimeZone != b.TimeZone ||
		!a.StartsAt.Equal(b.StartsAt) || len(a.Categories) != len(b.Categories) {
		return false
	}
	byCode := make(map[string]NewCategory, len(a.Categories))
	for _, c := range a.Categories {
		byCode[c.Code] = c
	}
	for _, c := range b.Categories {
		if byCode[c.Code] != c {
			return false
		}
	}
	return true
}

package event_test

import (
	"context"
	"errors"
	"testing"
	"time"

	. "concert-booking/server/internal/event"
)

type fakeAdminRepo struct {
	stored   map[string]NewEvent
	inserted int
}

func (f *fakeAdminRepo) InsertEvent(_ context.Context, e NewEvent) (bool, error) {
	if _, ok := f.stored[e.ID]; ok {
		return false, nil
	}
	f.stored[e.ID] = e
	f.inserted++
	return true, nil
}

func (f *fakeAdminRepo) StoredEvent(_ context.Context, id string) (NewEvent, error) {
	e, ok := f.stored[id]
	if !ok {
		return NewEvent{}, ErrNotFound
	}
	return e, nil
}

func (f *fakeAdminRepo) ListAdminEvents(_ context.Context, af AdminFilter) ([]AdminEvent, error) {
	return make([]AdminEvent, af.Limit+1), nil
}

func (f *fakeAdminRepo) AdminEvent(_ context.Context, id string) (AdminEventDetail, error) {
	if _, ok := f.stored[id]; !ok {
		return AdminEventDetail{}, ErrNotFound
	}
	return AdminEventDetail{AdminEvent: AdminEvent{ID: id}}, nil
}

func newEvent() NewEvent {
	return NewEvent{
		ID: "0b8d9c44-2f61-4c3e-a7a5-8f1d2e3c4b5a", Name: "Show", Venue: "Hall",
		StartsAt: time.Date(2027, 3, 2, 1, 0, 0, 0, time.UTC), TimeZone: "America/New_York",
		Categories: []NewCategory{{Code: "VIP", Name: "VIP", Quantity: 10, PriceCents: 100}, {Code: "GA", Name: "GA", Quantity: 5, PriceCents: 10}},
	}
}

func TestCreateIsIdempotentOnID(t *testing.T) {
	repo := &fakeAdminRepo{stored: map[string]NewEvent{}}
	svc := NewAdminService(repo, time.Now)
	ctx := context.Background()

	first, err := svc.Create(ctx, newEvent())
	if err != nil || !first.Created {
		t.Fatalf("first: %+v %v", first, err)
	}

	// The same event, its categories in another order and its time in another zone.
	again := newEvent()
	again.Categories[0], again.Categories[1] = again.Categories[1], again.Categories[0]
	again.StartsAt = again.StartsAt.In(time.FixedZone("x", 3600))
	repeat, err := svc.Create(ctx, again)
	if err != nil || repeat.Created || repo.inserted != 1 {
		t.Fatalf("repeat: %+v %v, inserted %d", repeat, err, repo.inserted)
	}

	changed := newEvent()
	changed.Categories[1].PriceCents = 11
	if _, err := svc.Create(ctx, changed); !errors.Is(err, ErrEventExists) {
		t.Fatalf("changed: want EVENT_EXISTS, got %v", err)
	}
}

func TestAdminListTrimsTheExtraEvent(t *testing.T) {
	svc := NewAdminService(&fakeAdminRepo{}, time.Now)
	page, err := svc.List(context.Background(), AdminFilter{Limit: 3})
	if err != nil || len(page.Events) != 3 || !page.More {
		t.Fatalf("got %d events, more=%v, %v", len(page.Events), page.More, err)
	}
}

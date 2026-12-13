package booking_test

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"testing"

	. "concert-booking/server/internal/booking"
)

// fakeRepository is one in-memory transaction that records what was done.
type fakeRepository struct {
	claimed   bool // the key is already taken
	stored    StoredResponse
	inventory Inventory
	commitErr error

	decremented []Item
	inserted    *Booking
	enqueued    []string
	committed   bool
}

func (f *fakeRepository) InTx(_ context.Context, fn func(Tx) error) error {
	if err := fn(f); err != nil {
		return err
	}
	if f.commitErr != nil {
		return f.commitErr
	}
	f.committed = true
	return nil
}

func (f *fakeRepository) ClaimKey(context.Context, string, string, string) (bool, error) {
	return !f.claimed, nil
}

func (f *fakeRepository) StoredResponse(context.Context, string, string) (StoredResponse, error) {
	return f.stored, nil
}

func (f *fakeRepository) LockInventory(context.Context, string, []string) (Inventory, error) {
	return f.inventory, nil
}

func (f *fakeRepository) DecrementInventory(_ context.Context, _, tier string, quantity int) error {
	f.decremented = append(f.decremented, Item{Tier: tier, Quantity: quantity})
	return nil
}

func (f *fakeRepository) InsertBooking(_ context.Context, b *Booking, _, _ string) error {
	b.ID = "booking-1"
	f.inserted = b
	return nil
}

func (f *fakeRepository) EnqueueConfirmation(_ context.Context, bookingID string) error {
	f.enqueued = append(f.enqueued, bookingID)
	return nil
}

func (f *fakeRepository) SaveResponse(context.Context, string, string, string, int, []byte) ([]byte, error) {
	return []byte("stored"), nil
}

func stocked(available int) *fakeRepository {
	return &fakeRepository{inventory: Inventory{Tiers: map[string]Stock{"VIP": {PriceCents: 12345, Available: available}}}}
}

func attempt(repo *fakeRepository, req Request) (Result, error) {
	return NewService(repo, LocalSimulator{}).Book(context.Background(), req, EncodeResponse)
}

func TestServiceConfirms(t *testing.T) {
	repo := stocked(5)
	res, err := attempt(repo, validRequest())
	if err != nil || res.Status != http.StatusCreated || string(res.Body) != "stored" || !repo.committed {
		t.Fatalf("got %+v, %v", res, err)
	}
	if !slices.Equal(repo.decremented, []Item{{Tier: "VIP", Quantity: 2}}) || repo.inserted.TotalPriceCents != 24690 {
		t.Fatalf("decremented %v, booked %+v", repo.decremented, repo.inserted)
	}
}

func TestServiceDeclinedPaymentConsumesNothing(t *testing.T) {
	repo := stocked(5)
	req := validRequest()
	req.SimulatePaymentFailure = true
	res, err := attempt(repo, req)
	if err != nil || res.Status != http.StatusPaymentRequired || !repo.committed {
		t.Fatalf("got %+v, %v", res, err)
	}
	if repo.decremented != nil || repo.inserted.Status != StatusPaymentFailed {
		t.Fatalf("decremented %v, booked %+v", repo.decremented, repo.inserted)
	}
}

func TestServiceRejectionsWriteNothing(t *testing.T) {
	closed := stocked(5)
	closed.inventory.Started = true
	cases := []struct {
		name string
		repo *fakeRepository
		want error
	}{
		{"short", stocked(1), ErrInsufficientInventory},
		{"closed", closed, ErrEventClosed},
		{"unknown event", &fakeRepository{inventory: Inventory{Tiers: map[string]Stock{}}}, ErrEventNotFound},
	}
	for _, tc := range cases {
		_, err := attempt(tc.repo, validRequest())
		if !errors.Is(err, tc.want) || tc.repo.committed || tc.repo.inserted != nil || tc.repo.decremented != nil {
			t.Errorf("%s: got %v, committed=%v", tc.name, err, tc.repo.committed)
		}
	}
}

func TestServiceReplay(t *testing.T) {
	req := validRequest()
	repo := &fakeRepository{claimed: true, stored: StoredResponse{RequestHash: req.Hash(), Status: 201, Body: []byte("earlier")}}
	res, err := attempt(repo, req)
	if err != nil || !res.Replayed || res.Status != 201 || string(res.Body) != "earlier" || repo.inserted != nil {
		t.Fatalf("got %+v, %v", res, err)
	}

	req.Quantity = 3
	if _, err := attempt(repo, req); !errors.Is(err, ErrIdempotencyKeyReused) {
		t.Fatalf("got %v", err)
	}
}

func TestServiceReturnsNoResultIfCommitFails(t *testing.T) {
	repo := stocked(5)
	repo.commitErr = errors.New("commit failed")
	res, err := attempt(repo, validRequest())
	if !errors.Is(err, repo.commitErr) || res.Status != 0 || res.Body != nil {
		t.Fatalf("got %+v, %v", res, err)
	}
}

func TestServiceQueuesEmailOnlyForConfirmedBookingsWithOne(t *testing.T) {
	cases := []struct {
		name    string
		email   string
		decline bool
		want    []string
	}{
		{"confirmed", "fan@example.com", false, []string{"booking-1"}},
		{"declined", "fan@example.com", true, nil},
		{"no email", "", false, nil},
	}
	for _, tc := range cases {
		repo := stocked(5)
		req := validRequest()
		req.Email, req.SimulatePaymentFailure = tc.email, tc.decline
		if _, err := attempt(repo, req); err != nil || !slices.Equal(repo.enqueued, tc.want) {
			t.Errorf("%s: queued %v, want %v (err %v)", tc.name, repo.enqueued, tc.want, err)
		}
	}
}

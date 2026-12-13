package booking

import (
	"context"
	"errors"
	"fmt"
)

type service struct {
	repo     Repository
	payments PaymentSimulator
}

// NewService returns the booking service.
func NewService(repo Repository, payments PaymentSimulator) Service {
	return &service{repo: repo, payments: payments}
}

// Book runs one booking attempt in a single transaction.
//
// Correctness guarantees:
//   - Idempotency: the (user, idempotency key) pair is claimed first. A retry
//     with the same key gets the stored response back; nothing else is written.
//   - No overselling: the inventory rows are locked, so bookings for an
//     event/tier run one at a time, and the availability check and the
//     decrement happen under the same lock.
//   - No deadlocks: rows are always locked in tier order, whatever order the
//     request lists them in.
//   - Atomicity: every tier's decrement, the booking and the stored response
//     commit together or not at all. Every error rolls back, which also
//     releases the key claim so the client may retry with the same key.
//
// A result is returned only after the commit.
func (s *service) Book(ctx context.Context, req Request, encode Encoder) (Result, error) {
	var res Result
	err := s.repo.InTx(ctx, func(tx Tx) (err error) {
		res, err = s.book(ctx, tx, req, encode)
		return err
	})
	if err != nil {
		return Result{}, err
	}
	return res, nil
}

func (s *service) book(ctx context.Context, tx Tx, req Request, encode Encoder) (Result, error) {
	hash := req.Hash()

	// Step 1: claim the idempotency key.
	claimed, err := tx.ClaimKey(ctx, req.MockUserID, req.IdempotencyKey, hash)
	if err != nil {
		return Result{}, err
	}
	if !claimed {
		return replay(ctx, tx, req, hash)
	}

	// Step 2: lock the inventory rows. Concurrent bookings for any of these
	// tiers wait until this transaction ends, then read the updated quantities.
	lines := req.Lines()
	tiers := make([]string, len(lines))
	for i, l := range lines {
		tiers[i] = l.Tier
	}
	inv, err := tx.LockInventory(ctx, req.EventID, tiers)
	if err != nil {
		return Result{}, err
	}
	if len(inv.Tiers) != len(lines) {
		return Result{}, ErrEventNotFound
	}
	if inv.Started {
		return Result{}, ErrEventClosed
	}

	// Step 3: check availability while holding the locks. All-or-nothing across
	// tiers: report every short one and book none.
	var short []Shortage
	for _, l := range lines {
		if stock := inv.Tiers[l.Tier]; stock.Available < l.Quantity {
			short = append(short, Shortage{Tier: l.Tier, Available: stock.Available})
		}
	}
	if short != nil {
		return Result{}, InsufficientInventory(short...)
	}

	// Step 4: price the booking and take payment.
	b := price(req, inv)
	if err := s.payments.Charge(ctx, b.TotalPriceCents, req.SimulatePaymentFailure); err != nil {
		if !errors.Is(err, ErrPaymentDeclined) {
			return Result{}, fmt.Errorf("charge payment: %w", err)
		}
		b.Status = StatusPaymentFailed
	}

	// Step 5: only a successful payment consumes inventory.
	if b.Status == StatusConfirmed {
		for _, item := range b.Items {
			if err := tx.DecrementInventory(ctx, req.EventID, item.Tier, item.Quantity); err != nil {
				return Result{}, err
			}
		}
	}

	// Step 6: record the booking and its lines, for declined payments too.
	if err := tx.InsertBooking(ctx, &b, req.MockUserID, req.Email); err != nil {
		return Result{}, err
	}

	// The email is queued in this transaction, so a committed booking cannot
	// lose it, and it is sent after the commit.
	if b.Status == StatusConfirmed && req.Email != "" {
		if err := tx.EnqueueConfirmation(ctx, b.ID); err != nil {
			return Result{}, err
		}
	}

	// Step 7: store the response for replays. The stored bytes are returned, so
	// the first response and every replay are byte-for-byte identical.
	status, body, err := encode(b)
	if err != nil {
		return Result{}, fmt.Errorf("marshal response: %w", err)
	}
	stored, err := tx.SaveResponse(ctx, req.MockUserID, req.IdempotencyKey, b.ID, status, body)
	if err != nil {
		return Result{}, err
	}
	return Result{Status: status, Body: stored}, nil
}

// price builds the booking. Prices come from the database, never the client.
func price(req Request, inv Inventory) Booking {
	b := Booking{EventID: req.EventID, Status: StatusConfirmed}
	for _, l := range req.Lines() {
		unit := inv.Tiers[l.Tier].PriceCents
		item := BookingItem{Tier: l.Tier, Quantity: l.Quantity, UnitPriceCents: unit, LineTotalCents: unit * l.Quantity}
		b.Items = append(b.Items, item)
		b.TotalPriceCents += item.LineTotalCents
	}
	if req.Legacy() {
		b.Tier, b.Quantity, b.UnitPriceCents = b.Items[0].Tier, b.Items[0].Quantity, b.Items[0].UnitPriceCents
	}
	return b
}

// replay handles a key that is already claimed by a committed transaction.
func replay(ctx context.Context, tx Tx, req Request, hash string) (Result, error) {
	rec, err := tx.StoredResponse(ctx, req.MockUserID, req.IdempotencyKey)
	if err != nil {
		return Result{}, err
	}
	if rec.RequestHash != hash {
		return Result{}, ErrIdempotencyKeyReused
	}
	// Records are only committed with a response, so this is unexpected.
	if rec.Status == 0 || rec.Body == nil {
		return Result{}, errors.New("idempotency record has no stored response")
	}
	return Result{Status: rec.Status, Body: rec.Body, Replayed: true}, nil
}
